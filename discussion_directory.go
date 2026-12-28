package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

const discussionDirectorySchema = `
CREATE TABLE IF NOT EXISTS discussion_directory (
 space INTEGER PRIMARY KEY REFERENCES discussion_spaces(id) ON DELETE CASCADE,
 slug TEXT UNIQUE,
 public INTEGER NOT NULL DEFAULT 0 CHECK(public IN (0,1)),
 folded_title TEXT NOT NULL,
 CHECK(public=0 OR slug IS NOT NULL)
);
CREATE INDEX IF NOT EXISTS discussion_directory_public ON discussion_directory(public,slug);
CREATE TABLE IF NOT EXISTS discussion_member_roles (
 space INTEGER NOT NULL,
 member INTEGER NOT NULL,
 role TEXT NOT NULL CHECK(role IN ('moderator','writer','reader')),
 PRIMARY KEY(space,member),
 FOREIGN KEY(space,member) REFERENCES discussion_members(space,member) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS discussion_bans (
 space INTEGER NOT NULL REFERENCES discussion_spaces(id) ON DELETE CASCADE,
 member INTEGER NOT NULL REFERENCES profiles(id),
 PRIMARY KEY(space,member)
);
CREATE TABLE IF NOT EXISTS discussion_topic_tags (
 topic INTEGER PRIMARY KEY REFERENCES discussion_topics(id) ON DELETE CASCADE,
 tag TEXT NOT NULL
);
`

const discussionLinkBase = "https://ye-chat.ru/server"

var discussionSlug = regexp.MustCompile("^[a-z0-9][a-z0-9-]{1,46}[a-z0-9]$")

type discussionDirectoryRoom struct {
	ID          int64                       `json:"id"`
	Title       string                      `json:"title"`
	Slug        string                      `json:"slug"`
	Public      bool                        `json:"is_public"`
	Joined      bool                        `json:"joined"`
	URL         string                      `json:"url"`
	Owner       bool                        `json:"is_owner"`
	Role        string                      `json:"role,omitempty"`
	Permissions *discussionCapabilitiesWire `json:"permissions,omitempty"`
}
type discussionDirectoryTopic struct {
	Kind    string `json:"kind,omitempty"`
	Private bool   `json:"private,omitempty"`
	Parent  int64  `json:"parent,omitempty"`
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Tag     string `json:"tag"`
}
type discussionDirectoryMember struct {
	RoleID             int64                       `json:"role_id,omitempty"`
	RoleName           string                      `json:"role_name,omitempty"`
	ID                 int                         `json:"id"`
	Username           string                      `json:"username"`
	PublicID           string                      `json:"public_id,omitempty"`
	Role               string                      `json:"role,omitempty"`
	Permissions        *discussionCapabilitiesWire `json:"permissions,omitempty"`
	CanEditPermissions bool                        `json:"can_edit_permissions,omitempty"`
	CanBan             bool                        `json:"can_ban,omitempty"`
}

func (s *service) bindDiscussionDirectoryRoutes(route func(string, http.HandlerFunc)) {
	route("GET /v1/spaces/discovery", s.authorize(s.discoverDiscussionSpaces))
	route("POST /v1/spaces/discovery", s.authorize(s.joinPublicDiscussionSpace))
	route("GET /v1/spaces/metadata/{space}", s.authorize(s.readDiscussionDirectory))
	route("POST /v1/spaces/metadata/{space}", s.authorize(s.changeDiscussionDirectory))
}
func canonicalDiscussionSlug(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	return value, discussionSlug.MatchString(value)
}
func (d *discussionDirectoryRoom) setPublicURL() {
	if d.Public && d.Slug != "" {
		d.URL = discussionLinkBase + "/" + d.Slug
	}
}
func discussionRole(ctx context.Context, q discussionQuery, space int64, actor int, owner bool) (string, error) {
	role, _, err := discussionRoomPermissions(ctx, q, space, actor, owner)
	return role, err
}
func (s *service) discoverDiscussionSpaces(w http.ResponseWriter, r *http.Request) {
	name := active(r).owner
	if !s.limit(w, r, "space-directory:"+name, 180, 60) {
		return
	}
	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	if query != "" {
		var valid bool
		query, valid = discussionText(query, 64, 256, false)
		if !valid {
			reject(w, 400, "invalid_space_query")
			return
		}
	}
	slug := q.Get("slug")
	if slug != "" {
		var valid bool
		slug, valid = canonicalDiscussionSlug(slug)
		if !valid {
			reject(w, 400, "invalid_space_slug")
			return
		}
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT s.id,s.title,d.slug,
 EXISTS(SELECT 1 FROM discussion_members m JOIN profiles p ON m.member=p.id WHERE m.space=s.id AND p.owner=?)
 FROM discussion_directory d JOIN discussion_spaces s ON s.id=d.space
 WHERE d.public=1 AND (?='' OR d.slug=?) AND
 (?='' OR instr(d.slug,?)>0 OR instr(d.folded_title,?)>0)
 ORDER BY d.slug LIMIT 40`, name, slug, slug, query, strings.ToLower(query), strings.ToLower(query))
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	out := []discussionDirectoryRoom{}
	for rows.Next() {
		item := discussionDirectoryRoom{Public: true}
		if err = rows.Scan(&item.ID, &item.Title, &item.Slug, &item.Joined); err != nil {
			internal(w, err)
			return
		}
		item.setPublicURL()
		out = append(out, item)
	}
	if err = rows.Err(); err != nil {
		internal(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	write(w, 200, map[string]any{"spaces": out})
}
func (s *service) joinPublicDiscussionSpace(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Slug string `json:"slug"`
	}
	if !readJSON(w, r, 1024, &input) {
		return
	}
	slug, ok := canonicalDiscussionSlug(input.Slug)
	if !ok {
		reject(w, 404, "space_unavailable")
		return
	}
	name := active(r).owner
	if !s.limit(w, r, "space-create-join:"+name, 30, 3600) {
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	var actor int
	if err = tx.QueryRowContext(ctx, `SELECT id FROM profiles WHERE owner=?`, name).Scan(&actor); err != nil {
		internal(w, err)
		return
	}
	room := discussionDirectoryRoom{Slug: slug, Public: true, Joined: true}
	var joined bool
	err = tx.QueryRowContext(ctx, `SELECT s.id,s.title,s.owner=?,
 EXISTS(SELECT 1 FROM discussion_members m WHERE m.space=s.id AND m.member=?)
 FROM discussion_spaces s JOIN discussion_directory d ON d.space=s.id WHERE d.public=1 AND d.slug=?`,
		actor, actor, slug).Scan(&room.ID, &room.Title, &room.Owner, &joined)
	if err != nil {
		discussionError(w, err)
		return
	}
	if !joined {
		if !discussionJoinAllowed(w, ctx, tx, room.ID, actor) {
			return
		}
		canJoin, seatErr := discussionRoomHasSeat(ctx, tx, room.ID, actor)
		if seatErr != nil {
			internal(w, seatErr)
			return
		}
		if !canJoin {
			reject(w, 409, "space_member_cap")
			return
		}
		var count int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM discussion_members WHERE member=?`, actor).Scan(&count); err != nil {
			internal(w, err)
			return
		}
		if count >= 200 {
			reject(w, 409, "space_membership_limit")
			return
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO discussion_members(space,member) VALUES(?,?)`, room.ID, actor); err != nil {
			internal(w, err)
			return
		}
	}
	var caps discussionCapabilities
	room.Role, caps, err = discussionRoomPermissions(ctx, tx, room.ID, actor, room.Owner)
	room.Permissions = caps.wire()
	if err != nil {
		internal(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	room.setPublicURL()
	w.Header().Set("Cache-Control", "private, no-store")
	write(w, 200, room)
}
func discussionReadDirectoryRoom(ctx context.Context, tx *sql.Tx, d discussionSpace, actor int) (discussionDirectoryRoom, error) {
	room := discussionDirectoryRoom{ID: d.ID, Title: d.Title, Owner: d.Owner, Joined: true}
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(slug,''),public FROM discussion_directory WHERE space=?`, d.ID).
		Scan(&room.Slug, &room.Public)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return room, err
	}
	var caps discussionCapabilities
	room.Role, caps, err = discussionRoomPermissions(ctx, tx, d.ID, actor, d.Owner)
	room.Permissions = caps.wire()
	room.setPublicURL()
	return room, err
}
func (s *service) readDiscussionDirectory(w http.ResponseWriter, r *http.Request) {
	id, ok := discussionID(w, r)
	if !ok {
		return
	}
	name := active(r).owner
	if !s.limit(w, r, "space-directory:"+name, 180, 60) {
		return
	}
	query := r.URL.Query()
	withMembers := query.Get("members") == "1"
	withRecipients := query.Get("recipients") == "1"
	if withMembers && withRecipients {
		reject(w, 400, "invalid_space_page")
		return
	}
	var after int64
	if raw := query.Get("after"); raw != "" {
		var err error
		after, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || after < 0 || (!withMembers && !withRecipients) {
			reject(w, 400, "invalid_space_page")
			return
		}
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	d, actor, _, err := discussionMember(ctx, tx, id, name)
	if err != nil {
		discussionError(w, err)
		return
	}
	caps, err := discussionCapabilitiesFor(ctx, tx, id, actor, d.Owner)
	if err != nil {
		discussionError(w, err)
		return
	}
	if withRecipients {
		if !caps.has(discussionCapEphemeral) {
			reject(w, 403, "space_ephemeral_forbidden")
			return
		}
		members, next, err := discussionListRecipients(ctx, tx, id, actor, after)
		if err != nil {
			internal(w, err)
			return
		}
		if err = tx.Commit(); err != nil {
			internal(w, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		write(w, 200, map[string]any{"members": members, "next": next})
		return
	}
	if withMembers && !caps.has(discussionCapListMembers) {
		reject(w, 403, "space_members_forbidden")
		return
	}
	room, err := discussionReadDirectoryRoom(ctx, tx, d, actor)
	if err != nil {
		discussionError(w, err)
		return
	}
	rows, err := tx.QueryContext(ctx, `SELECT t.id,t.title,COALESCE(g.tag,'') FROM discussion_topics t
 LEFT JOIN discussion_topic_tags g ON g.topic=t.id WHERE t.space=? ORDER BY coalesce((SELECT pos FROM category_positions WHERE space=t.space AND title=coalesce(g.tag,'')),999),coalesce((SELECT pos FROM channel_positions WHERE topic=t.id),999),t.id LIMIT 50`, id)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	topics := []discussionDirectoryTopic{}
	for rows.Next() {
		var t discussionDirectoryTopic
		if err = rows.Scan(&t.ID, &t.Title, &t.Tag); err != nil {
			internal(w, err)
			return
		}
		if channelVisible(tx, id, t.ID, actor) {
			if e := tx.QueryRow("SELECT kind,hidden,parent FROM community_channels WHERE topic=?", t.ID).Scan(&t.Kind, &t.Private, &t.Parent); e != nil && !errors.Is(e, sql.ErrNoRows) {
				internal(w, e)
				return
			}
			topics = append(topics, t)
		}
	}
	if err = rows.Err(); err != nil {
		internal(w, err)
		return
	}
	if err = rows.Close(); err != nil {
		internal(w, err)
		return
	}
	out := map[string]any{"space": room, "topics": topics}
	if err = s.communityRead(tx, id, actor, d.Owner, out); err != nil {
		internal(w, err)
		return
	}
	if d.Owner {
		roles, err := namedRoles(ctx, tx, id)
		if err != nil {
			internal(w, err)
			return
		}
		out["roles"] = roles
	}
	if withMembers {
		members, next, err := discussionListMembers(ctx, tx, id, actor, after, d.Owner, caps)
		if err != nil {
			internal(w, err)
			return
		}
		out["members"], out["next"] = members, next
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	write(w, 200, out)
}
func discussionListMembers(ctx context.Context, tx *sql.Tx, id int64, actor int, after int64, owner bool, caps discussionCapabilities) ([]discussionDirectoryMember, int, error) {
	admin := owner || caps.has(discussionCapManageMembers) || caps.has(discussionCapBanMembers)
	rows, err := tx.QueryContext(ctx, `SELECT p.id,p.owner,COALESCE((SELECT public_id FROM public_profile_ids WHERE profile_id=p.id),''),
 CASE WHEN s.owner=p.id THEN 'owner' ELSE COALESCE(r.role,'writer') END AS role, c.mask,COALESCE(n.id,0),COALESCE(n.title,'')
 FROM discussion_members m JOIN profiles p ON p.id=m.member JOIN discussion_spaces s ON s.id=m.space
 LEFT JOIN discussion_member_roles r ON r.space=m.space AND r.member=m.member
 LEFT JOIN discussion_custom_permissions c ON c.space=m.space AND c.member=m.member
 LEFT JOIN discussion_role_links l ON l.space=m.space AND l.member=m.member
 LEFT JOIN discussion_named_roles n ON n.space=l.space AND n.id=l.role
 WHERE m.space=? AND p.id>? AND NOT EXISTS(SELECT 1 FROM discussion_bans b WHERE b.space=m.space AND b.member=m.member)
 UNION ALL SELECT p.id,p.owner,COALESCE((SELECT public_id FROM public_profile_ids WHERE profile_id=p.id),''),'banned',NULL,0,'' FROM discussion_bans b JOIN profiles p ON p.id=b.member
 WHERE b.space=? AND p.id>? AND ? ORDER BY 1 LIMIT 51`, id, after, id, after, owner)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	members := []discussionDirectoryMember{}
	next := 0
	for rows.Next() {
		if len(members) == 50 {
			next = members[49].ID
			break
		}
		var m discussionDirectoryMember
		var custom sql.NullInt64
		if err = rows.Scan(&m.ID, &m.Username, &m.PublicID, &m.Role, &custom, &m.RoleID, &m.RoleName); err != nil {
			return nil, 0, err
		}
		if admin {
			role, memberCaps := discussionEffectivePermissions(m.Role, custom)
			m.Role = role
			m.Permissions = memberCaps.wire()
			m.CanEditPermissions = discussionCanEditTarget(owner, actor, m.ID, role, caps, memberCaps)
			m.CanBan = discussionCanBanTarget(owner, actor, m.ID, role, caps, memberCaps)
		} else {
			m.Role = ""
		}
		members = append(members, m)
	}
	return members, next, rows.Err()
}

func discussionJoinAllowed(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, id int64, actor int) bool {
	var paused bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM community_config WHERE space=? AND paused=1) AND NOT EXISTS(SELECT 1 FROM discussion_members WHERE space=? AND member=?)", id, id, actor).Scan(&paused); err != nil {
		internal(w, err)
		return false
	}
	if paused {
		reject(w, 403, "space_paused")
		return false
	}
	var banned bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM discussion_bans WHERE space=? AND member=?)`, id, actor).Scan(&banned); err != nil {
		internal(w, err)
		return false
	}
	if banned {
		reject(w, 403, "space_access_revoked")
		return false
	}
	return true
}

func discussionRoomHasSeat(ctx context.Context, tx *sql.Tx, space int64, actor int) (bool, error) {
	var canJoin bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM discussion_members WHERE space=? AND member=?) OR
 (SELECT COUNT(*) FROM discussion_members WHERE space=?)<100`, space, actor, space).Scan(&canJoin)
	return canJoin, err
}

type discussionDirectoryInput struct {
	communityInput
	RoleID         int64                       `json:"role_id"`
	Revision       int64                       `json:"revision"`
	Action         string                      `json:"action"`
	Title          *string                     `json:"title"`
	Slug           *string                     `json:"slug"`
	Public         *bool                       `json:"is_public"`
	Member         int                         `json:"member"`
	MemberPublicID string                      `json:"member_id"`
	Role           string                      `json:"role"`
	Topic          int64                       `json:"topic"`
	Tag            *string                     `json:"tag"`
	Permissions    *discussionCapabilitiesWire `json:"permissions"`
}

func (s *service) changeDiscussionDirectory(w http.ResponseWriter, r *http.Request) {
	id, ok := discussionID(w, r)
	if !ok {
		return
	}
	var in discussionDirectoryInput
	if !readJSON(w, r, 72<<10, &in) {
		return
	}
	name := active(r).owner
	if !s.limit(w, r, "space-directory-change:"+name, 60, 60) {
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()
	d, actor, _, err := discussionMember(ctx, tx, id, name)
	if err != nil {
		discussionError(w, err)
		return
	}
	caps, err := discussionCapabilitiesFor(ctx, tx, id, actor, d.Owner)
	if err != nil {
		discussionError(w, err)
		return
	}
	if !resolveDiscussionPublicMembers(w, ctx, tx, &in) {
		return
	}
	var out any
	if !d.Owner && (muted(tx, id, actor, s.stamp()) || (in.Action == "ban" || in.Action == "permissions") && extraProtected(tx, id, in.Member)) {
		reject(w, 403, "space_protected")
		return
	}
	switch in.Action {
	case "settings":
		if !caps.has(discussionCapSettings) || (!d.Owner && (in.Slug != nil || in.Public != nil)) {
			reject(w, 403, "space_settings_forbidden")
			return
		}
		var room discussionDirectoryRoom
		room, err = discussionReadDirectoryRoom(ctx, tx, d, actor)
		if err != nil {
			break
		}
		out, err = discussionUpdateDirectory(w, ctx, tx, room, in)
	case "role_save", "role_delete", "role_assign", "role_members":
		if !d.Owner {
			reject(w, 403, "space_owner_required")
			return
		}
		out, err = changeNamedRole(w, ctx, tx, id, actor, in)
	case "role":
		reject(w, 409, "space_custom_permissions_required")
		return
	case "permissions":
		if !caps.has(discussionCapManageMembers | discussionCapListMembers) {
			reject(w, 403, "space_permissions_forbidden")
			return
		}
		out, err = discussionUpdateCapabilities(w, ctx, tx, id, actor, d.Owner, caps, in)
		if err == nil && out != nil {
			if _, err = tx.Exec("DELETE FROM community_secondary WHERE space=? AND member=?", id, in.Member); err == nil {
				_, err = tx.ExecContext(ctx, "DELETE FROM discussion_role_links WHERE space=? AND member=?", id, in.Member)
			}
		}
	case "ban", "unban":
		var allowed bool
		allowed, err = discussionAllowBan(w, ctx, tx, id, actor, d.Owner, caps, in)
		if err != nil || !allowed {
			break
		}
		out, err = discussionChangeBan(w, ctx, tx, id, actor, in)
	case "topic":
		if !caps.has(discussionCapEditTopics) {
			reject(w, 403, "space_topic_edit_forbidden")
			return
		}
		if !channelVisible(tx, id, in.Topic, actor) {
			reject(w, 404, "space_topic_unknown")
			return
		}
		out, err = discussionUpdateTopic(w, ctx, tx, id, in)
	default:
		out, err = s.communityUpdate(w, ctx, tx, id, actor, d.Owner, in)
	}
	if err != nil {
		discussionError(w, err)
		return
	}
	if out == nil {
		return
	}
	target := int64(in.Member)
	if in.Action == "role_members" {
		target = in.RoleID
	}
	if target == 0 {
		target = in.RoleID
	}
	if target == 0 {
		target = in.Topic
	}
	if target == 0 {
		target = in.Link
	}
	if target == 0 {
		if result, ok := out.(obj); ok {
			switch in.Action {
			case "channel", "invite_create":
				target, _ = result["id"].(int64)
			case "role_save":
				if roles, ok := result["roles"].([]namedRole); ok && in.Title != nil {
					for _, role := range roles {
						if strings.EqualFold(role.Title, strings.TrimSpace(*in.Title)) {
							target = role.ID
							break
						}
					}
				}
			}
		}
	}
	if err = audit(tx, id, actor, in.Action, target, s.stamp()); err != nil {
		internal(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	write(w, 200, out)
}
func discussionUpdateDirectory(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, room discussionDirectoryRoom, in discussionDirectoryInput) (any, error) {
	if in.Title == nil && in.Slug == nil && in.Public == nil {
		reject(w, 400, "invalid_space_settings")
		return nil, nil
	}
	if in.Title != nil {
		title, valid := discussionText(*in.Title, 64, 256, false)
		if !valid {
			reject(w, 400, "invalid_space_title")
			return nil, nil
		}
		room.Title = title
	}
	if in.Slug != nil {
		requested := strings.TrimSpace(*in.Slug)
		// A blank field in a title-only request cannot erase a previously issued link.
		if requested != "" {
			slug, valid := canonicalDiscussionSlug(requested)
			if !valid {
				reject(w, 400, "invalid_space_slug")
				return nil, nil
			}
			if room.Slug != "" && room.Slug != slug {
				reject(w, 409, "space_slug_fixed")
				return nil, nil
			}
			var taken bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM discussion_directory WHERE slug=? AND space<>?)`, slug, room.ID).Scan(&taken)
			if err != nil {
				return nil, err
			}
			if taken {
				reject(w, 409, "space_slug_taken")
				return nil, nil
			}
			room.Slug = slug
		}
	}
	if in.Public != nil {
		room.Public = *in.Public
	}
	if room.Public && room.Slug == "" {
		reject(w, 400, "space_slug_required")
		return nil, nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE discussion_spaces SET title=? WHERE id=?`, room.Title, room.ID)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO discussion_directory(space,slug,public,folded_title) VALUES(?,NULLIF(?,''),?,?)
 ON CONFLICT(space) DO UPDATE SET slug=excluded.slug,public=excluded.public,folded_title=excluded.folded_title`,
		room.ID, room.Slug, room.Public, strings.ToLower(room.Title))
	if err != nil {
		return nil, err
	}
	room.URL = ""
	room.setPublicURL()
	return room, nil
}
func discussionUpdateTopic(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, id int64, in discussionDirectoryInput) (any, error) {
	if in.Topic < 1 || (in.Title == nil && in.Tag == nil) {
		reject(w, 400, "invalid_space_topic")
		return nil, nil
	}
	out := discussionDirectoryTopic{ID: in.Topic}
	err := tx.QueryRowContext(ctx, `SELECT t.title,COALESCE(g.tag,'') FROM discussion_topics t
 LEFT JOIN discussion_topic_tags g ON g.topic=t.id WHERE t.id=? AND t.space=?`, in.Topic, id).Scan(&out.Title, &out.Tag)
	if err != nil {
		return nil, err
	}
	if in.Title != nil {
		title, valid := discussionText(*in.Title, 80, 320, false)
		if !valid {
			reject(w, 400, "invalid_space_title")
			return nil, nil
		}
		out.Title = title
	}
	if in.Tag != nil {
		tag := strings.TrimSpace(*in.Tag)
		if tag != "" {
			var valid bool
			tag, valid = discussionText(tag, 24, 96, false)
			if !valid {
				reject(w, 400, "invalid_space_tag")
				return nil, nil
			}
		}
		out.Tag = tag
	}
	_, err = tx.ExecContext(ctx, `UPDATE discussion_topics SET title=? WHERE id=? AND space=?`, out.Title, in.Topic, id)
	if err != nil {
		return nil, err
	}
	if out.Tag == "" {
		_, err = tx.ExecContext(ctx, `DELETE FROM discussion_topic_tags WHERE topic=?`, in.Topic)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO discussion_topic_tags(topic,tag) VALUES(?,?)
 ON CONFLICT(topic) DO UPDATE SET tag=excluded.tag`, in.Topic, out.Tag)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func discussionChangeBan(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, room int64, owner int, in discussionDirectoryInput) (any, error) {
	if in.Member <= 0 || in.Member == owner {
		reject(w, 400, "invalid_space_member")
		return nil, nil
	}
	if in.Action == "unban" {
		_, err := tx.ExecContext(ctx, `DELETE FROM discussion_bans WHERE space=? AND member=?`, room, in.Member)
		return map[string]bool{"banned": false}, err
	}
	var known bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM discussion_members WHERE space=? AND member=?)
		OR EXISTS(SELECT 1 FROM discussion_bans WHERE space=? AND member=?)`, room, in.Member, room, in.Member).Scan(&known); err != nil {
		return nil, err
	}
	if !known {
		return nil, sql.ErrNoRows
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO discussion_bans(space,member) VALUES(?,?) ON CONFLICT DO NOTHING`, room, in.Member); err != nil {
		return nil, err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM discussion_members WHERE space=? AND member=?`, room, in.Member)
	return map[string]bool{"banned": true}, err
}
