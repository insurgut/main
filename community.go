package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"net/http"
	"strconv"
	"strings"
)

const communitySchema = `
CREATE TABLE IF NOT EXISTS channel_positions(topic INTEGER PRIMARY KEY, pos INTEGER);
CREATE TABLE IF NOT EXISTS category_positions(space INTEGER,title TEXT,pos INTEGER, PRIMARY KEY(space,title));
CREATE TABLE IF NOT EXISTS community_config(space INTEGER PRIMARY KEY REFERENCES discussion_spaces(id), delay INTEGER DEFAULT 0, burst INTEGER DEFAULT 0, paused INTEGER DEFAULT 0, icon TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS community_roles(role INTEGER PRIMARY KEY REFERENCES discussion_named_roles(id) ON DELETE CASCADE, color TEXT, flags TEXT);
CREATE TABLE IF NOT EXISTS community_secondary(space INTEGER,member INTEGER,role INTEGER,PRIMARY KEY(space,member,role),
 FOREIGN KEY(space,member) REFERENCES discussion_custom_permissions(space,member) ON DELETE CASCADE, FOREIGN KEY(space,role) REFERENCES discussion_named_roles(space,id) ON DELETE CASCADE);
CREATE VIEW IF NOT EXISTS community_assignments AS SELECT space,member,role FROM discussion_role_links UNION SELECT space,member,role FROM community_secondary;
CREATE TABLE IF NOT EXISTS community_categories(space INTEGER REFERENCES discussion_spaces(id),title TEXT,PRIMARY KEY(space,title));
CREATE TABLE IF NOT EXISTS community_channels(topic INTEGER PRIMARY KEY REFERENCES discussion_topics(id), parent INTEGER DEFAULT 0,kind TEXT DEFAULT 'text', hidden INTEGER DEFAULT 0, archived INTEGER DEFAULT 0,roles TEXT DEFAULT '[]',people TEXT DEFAULT '[]');
CREATE TABLE IF NOT EXISTS community_links(id INTEGER PRIMARY KEY,space INTEGER REFERENCES discussion_spaces(id),digest BLOB UNIQUE,secret BLOB,expires INTEGER,quota INTEGER,used INTEGER DEFAULT 0,creator INTEGER);
CREATE INDEX IF NOT EXISTS community_links_space ON community_links(space,expires);
CREATE TABLE IF NOT EXISTS community_audit(id INTEGER PRIMARY KEY,space INTEGER REFERENCES discussion_spaces(id),actor INTEGER,action TEXT,target INTEGER,at INTEGER);
CREATE INDEX IF NOT EXISTS community_log ON community_audit(space,id);
CREATE TABLE IF NOT EXISTS community_limits(space INTEGER,member INTEGER,until_time INTEGER,PRIMARY KEY(space,member),FOREIGN KEY(space,member) REFERENCES discussion_members(space,member) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS community_removed(post INTEGER PRIMARY KEY REFERENCES discussion_posts(id));
CREATE INDEX IF NOT EXISTS community_flood ON discussion_posts(space,writer,created);
`

type obj = map[string]any
type communityInput struct {
	InsertBefore int64    `json:"insert_before"`
	Order        []int64  `json:"order"`
	Groups       []string `json:"groups"`
	Moves        []struct {
		ID  int64  `json:"id"`
		Tag string `json:"tag"`
	} `json:"moves"`
	Parent    int64    `json:"parent"`
	Color     string   `json:"color"`
	Extras    []string `json:"extras"`
	Members   []int    `json:"members"`
	MemberIDs []string `json:"member_ids"`
	Roles     []int64  `json:"roles"`
	Kind      string   `json:"kind"`
	Private   bool     `json:"private"`
	Seconds   int      `json:"seconds"`
	Quota     int      `json:"quota"`
	Link      int64    `json:"link"`
	Enabled   bool     `json:"enabled"`
	Icon      *string  `json:"icon"`
}

var extraNames = strings.Fields("create_invites list_invites revoke_invites view_audit manage_automod manage_slowmode bypass_automod restrict_members kick_members manage_categories archive_channels create_private create_forums remove_posts edit_icon create_voice connect_voice speak_voice")

func jsonString(v any) string { b, _ := json.Marshal(v); return string(b) }
func granted(tx *sql.Tx, id int64, actor int, flag string) bool {
	var yes bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM discussion_spaces WHERE id=? AND owner=?) OR EXISTS(SELECT 1 FROM community_assignments a JOIN community_roles r ON r.role=a.role,json_each(r.flags) f WHERE a.space=? AND a.member=? AND f.value=?)`, id, actor, id, actor, flag).Scan(&yes)
	return err == nil && yes
}
func extraProtected(tx *sql.Tx, id int64, member int) bool {
	var count int
	return tx.QueryRow("SELECT COUNT(*) FROM community_assignments WHERE space=? AND member=?", id, member).Scan(&count) != nil || count > 0
}
func audit(tx *sql.Tx, id int64, actor int, action string, target, now int64) error {
	_, e := tx.Exec("INSERT INTO community_audit(space,actor,action,target,at) VALUES(?,?,?,?,?)", id, actor, action, target, now)
	return e
}
func channelVisible(tx *sql.Tx, id, topic int64, member int) bool {
	if topic == 0 {
		return true
	}
	var ok bool
	err := tx.QueryRow(`SELECT coalesce(c.archived,0)=0 AND NOT EXISTS(SELECT 1 FROM community_channels parent WHERE parent.topic=c.parent AND parent.archived=1) AND (s.owner=? OR coalesce(c.hidden,0)=0 OR EXISTS(SELECT 1 FROM json_each(c.people) WHERE value=?) OR EXISTS(SELECT 1 FROM community_assignments a,json_each(c.roles) j WHERE a.role=j.value AND a.space=s.id AND a.member=?)) FROM discussion_topics t JOIN discussion_spaces s ON s.id=t.space LEFT JOIN community_channels c ON c.topic=t.id WHERE s.id=? AND t.id=?`, member, member, member, id, topic).Scan(&ok)
	return err == nil && ok
}
func topicKeys(tx *sql.Tx, id, topic int64, keys []discussionPeerKey) []discussionPeerKey {
	if topic == 0 {
		return keys
	}
	out := keys[:0]
	for _, p := range keys {
		if channelVisible(tx, id, topic, int(p.ID)) {
			out = append(out, p)
		}
	}
	return out
}
func muted(tx *sql.Tx, id int64, member int, now int64) bool {
	var yes bool
	return tx.QueryRow("SELECT EXISTS(SELECT 1 FROM community_limits WHERE space=? AND member=? AND until_time>?)", id, member, now).Scan(&yes) != nil || yes
}
func permitPost(w http.ResponseWriter, tx *sql.Tx, id int64, member int, now int64) bool {
	if muted(tx, id, member, now) {
		reject(w, 403, "member_restricted")
		return false
	}
	if granted(tx, id, member, "bypass_automod") {
		return true
	}
	var delay, burst, count int
	err := tx.QueryRow("SELECT delay,burst FROM community_config WHERE space=?", id).Scan(&delay, &burst)
	if errors.Is(err, sql.ErrNoRows) {
		return true
	}
	if err != nil {
		internal(w, err)
		return false
	}
	for _, rule := range [][2]int{{delay, 1}, {10, burst}} {
		if rule[0] == 0 || rule[1] == 0 {
			continue
		}
		err = tx.QueryRow(`SELECT (SELECT COUNT(*) FROM discussion_posts WHERE space=? AND writer=? AND created>?) + (SELECT COUNT(*) FROM discussion_notices WHERE space=? AND writer=? AND created>?)`, id, member, now-int64(rule[0]), id, member, now-int64(rule[0])).Scan(&count)
		if err != nil {
			internal(w, err)
			return false
		}
		if count >= rule[1] {
			reject(w, 429, "space_slowmode")
			return false
		}
	}
	return true
}
func validIcon(s string) bool {
	if s == "" {
		return true
	}
	b, e := base64.StdEncoding.DecodeString(s)
	if e != nil || len(b) > 48000 {
		return false
	}
	c, e := jpeg.DecodeConfig(bytes.NewReader(b))
	if e != nil || c.Width > 384 || c.Height > 384 {
		return false
	}
	_, e = jpeg.Decode(bytes.NewReader(b))
	return e == nil
}
func (s *service) communityUpdate(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, id int64, actor int, owner bool, in discussionDirectoryInput) (any, error) {
	invalid := func() (any, error) { reject(w, 400, "invalid_space_option"); return nil, nil }
	deny := func() (any, error) { reject(w, 403, "space_permission_required"); return nil, nil }
	now := s.stamp()
	var err error
	permission := map[string]string{"invite_create": "create_invites", "invite_revoke": "revoke_invites", "invite_reset": "revoke_invites", "automod": "manage_automod", "slowmode": "manage_slowmode", "restrict": "restrict_members", "kick": "kick_members", "category": "manage_categories", "category_remove": "manage_categories", "archive": "archive_channels", "remove_post": "remove_posts", "icon": "edit_icon"}
	if flag, ok := permission[in.Action]; ok && !granted(tx, id, actor, flag) {
		return deny()
	}
	switch in.Action {
	case "invite_create":
		if in.Seconds < 60 || in.Seconds > 30*86400 || in.Quota < 0 || in.Quota > 100 {
			return invalid()
		}
		var n int
		if err = tx.QueryRow("SELECT COUNT(*) FROM community_links WHERE space=? AND expires>? AND (quota=0 OR used<quota)", id, now).Scan(&n); err != nil {
			return nil, err
		}
		if n >= 32 {
			reject(w, 409, "invite_limit")
			return nil, nil
		}
		code := base64.RawURLEncoding.EncodeToString(random(18))
		digest := sha256.Sum256([]byte(code))
		secret := s.sealSecret(fmt.Sprintf("invite:%d", id), []byte(code))
		result, err := tx.Exec("INSERT INTO community_links(space,digest,secret,expires,quota,creator) VALUES(?,?,?,?,?,?)", id, digest[:], secret, now+int64(in.Seconds), in.Quota, actor)
		if err != nil {
			return nil, err
		}
		linkID, err := result.LastInsertId()
		return obj{"id": linkID, "invite": code, "expires": now + int64(in.Seconds), "quota": in.Quota, "used": 0, "state": "active"}, err
	case "invite_revoke":
		res, e := tx.Exec("DELETE FROM community_links WHERE space=? AND id=?", id, in.Link)
		if e != nil {
			return nil, e
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, sql.ErrNoRows
		}
	case "invite_reset":
		if !owner {
			return deny()
		}
		code := base64.RawURLEncoding.EncodeToString(random(18))
		digest := sha256.Sum256([]byte(code))
		_, err = tx.Exec("UPDATE discussion_spaces SET invite_hash=?,invite_sealed=? WHERE id=?", digest[:], s.sealSecret(fmt.Sprintf("discussion-invite:%d", id), []byte(code)), id)
		return obj{"invite": code}, err
	case "automod", "slowmode", "icon":
		if _, err = tx.Exec("INSERT OR IGNORE INTO community_config(space) VALUES(?)", id); err != nil {
			return nil, err
		}
		switch in.Action {
		case "icon":
			if in.Icon == nil || !validIcon(*in.Icon) {
				return invalid()
			}
			_, err = tx.Exec("UPDATE community_config SET icon=? WHERE space=?", *in.Icon, id)
		case "slowmode":
			if in.Seconds < 0 || in.Seconds > 3600 {
				return invalid()
			}
			_, err = tx.Exec("UPDATE community_config SET delay=? WHERE space=?", in.Seconds, id)
		case "automod":
			if in.Quota < 0 || in.Quota > 100 {
				return invalid()
			}
			_, err = tx.Exec("UPDATE community_config SET burst=?,paused=? WHERE space=?", in.Quota, in.Enabled, id)
		}
	case "layout":
		return applyLayout(w, ctx, tx, id, actor, owner, in, 0)
	case "category", "category_remove":
		if in.Title == nil {
			return invalid()
		}
		title, ok := discussionText(*in.Title, 24, 96, false)
		if !ok {
			return invalid()
		}
		if in.Action == "category" {
			var n int
			if err = tx.QueryRow("SELECT COUNT(*) FROM community_categories WHERE space=?", id).Scan(&n); err != nil {
				return nil, err
			}
			if n >= 32 {
				return invalid()
			}
			_, err = tx.Exec("INSERT OR IGNORE INTO community_categories VALUES(?,?)", id, title)
			if err == nil && len(in.Groups) > 0 {
				return applyLayout(w, ctx, tx, id, actor, owner, in, 0)
			}
		} else {
			if _, err = tx.Exec("DELETE FROM discussion_topic_tags WHERE tag=? AND topic IN (SELECT id FROM discussion_topics WHERE space=?)", title, id); err == nil {
				_, err = tx.Exec("DELETE FROM community_categories WHERE space=? AND title=?", id, title)
				if err == nil {
					_, err = tx.Exec("DELETE FROM category_positions WHERE space=? AND title=?", id, title)
				}
			}
		}
	case "channel":
		caps, e := discussionCapabilitiesFor(ctx, tx, id, actor, owner)
		if e != nil {
			return nil, e
		}
		if !caps.has(discussionCapCreateTopics) || muted(tx, id, actor, now) || in.Private && !granted(tx, id, actor, "create_private") || in.Kind == "voice" && !granted(tx, id, actor, "create_voice") || in.Kind == "forum" && !granted(tx, id, actor, "create_forums") {
			return deny()
		}
		if in.Title == nil || in.Kind != "text" && in.Kind != "forum" && in.Kind != "voice" || len(in.Roles) > 32 || len(in.Members) > 100 {
			return invalid()
		}
		title, ok := discussionText(*in.Title, 80, 320, false)
		if !ok {
			return invalid()
		}
		var n int
		if err = tx.QueryRow("SELECT COUNT(*) FROM discussion_topics WHERE space=?", id).Scan(&n); err != nil {
			return nil, err
		}
		if n >= 50 {
			return invalid()
		}
		for _, r := range in.Roles {
			if err = tx.QueryRow("SELECT id FROM discussion_named_roles WHERE space=? AND id=?", id, r).Scan(&n); err != nil {
				return nil, err
			}
		}
		for _, m := range in.Members {
			if err = tx.QueryRow("SELECT member FROM discussion_members WHERE space=? AND member=?", id, m).Scan(&n); err != nil {
				return nil, err
			}
		}
		if in.Parent != 0 {
			if in.Kind != "text" || !channelVisible(tx, id, in.Parent, actor) {
				return deny()
			}
			var roles, people string
			if err = tx.QueryRow("SELECT hidden,roles,people FROM community_channels WHERE topic=? AND kind='forum'", in.Parent).Scan(&in.Private, &roles, &people); err != nil {
				return nil, err
			}
			if json.Unmarshal([]byte(roles), &in.Roles) != nil || json.Unmarshal([]byte(people), &in.Members) != nil {
				return invalid()
			}
		}
		if in.Private && !owner && in.Parent == 0 {
			in.Members = append(in.Members, actor)
		}
		res, e := tx.Exec("INSERT INTO discussion_topics(space,title,writer,created) VALUES(?,?,?,?)", id, title, actor, now)
		if e != nil {
			return nil, e
		}
		child, e := res.LastInsertId()
		if e != nil {
			return nil, e
		}
		if in.Tag != nil && *in.Tag != "" {
			tag, ok := discussionText(*in.Tag, 24, 96, false)
			if !ok {
				return invalid()
			}
			if _, err = tx.Exec("INSERT INTO discussion_topic_tags VALUES(?,?)", child, tag); err != nil {
				return nil, err
			}
		}
		_, err = tx.Exec("INSERT INTO community_channels(topic,parent,kind,hidden,roles,people) VALUES(?,?,?,?,?,?)", child, in.Parent, in.Kind, in.Private, jsonString(in.Roles), jsonString(in.Members))
		if err == nil && in.Parent == 0 && (len(in.Order)+len(in.Groups)+len(in.Moves) > 0) {
			if result, e := applyLayout(w, ctx, tx, id, actor, owner, in, child); e != nil || result == nil {
				return nil, e
			}
		}
		if err == nil && in.InsertBefore != 0 {
			if in.Parent != 0 || in.InsertBefore == child || !channelVisible(tx, id, in.InsertBefore, actor) {
				return invalid()
			}
			var tag string
			if in.Tag != nil {
				tag = strings.TrimSpace(*in.Tag)
			}
			if e := tx.QueryRow("SELECT 1 FROM discussion_topics t LEFT JOIN discussion_topic_tags g ON g.topic=t.id LEFT JOIN community_channels c ON c.topic=t.id WHERE t.space=? AND t.id=? AND coalesce(g.tag,'')=? AND coalesce(c.parent,0)=0", id, in.InsertBefore, tag).Scan(&n); e != nil {
				return invalid()
			}
			_, err = tx.Exec(`WITH ranked AS MATERIALIZED (
				SELECT t.id,row_number() OVER (ORDER BY coalesce(p.pos,999),t.id) AS seq FROM discussion_topics t
				LEFT JOIN channel_positions p ON p.topic=t.id WHERE t.space=? AND t.id<>?
			), anchor AS (SELECT seq FROM ranked WHERE id=?)
			INSERT OR REPLACE INTO channel_positions(topic,pos)
			SELECT id,seq+(seq>=(SELECT seq FROM anchor)) FROM ranked
			UNION ALL SELECT ?,seq FROM anchor`, id, child, in.InsertBefore, child)
		}
		return obj{"id": child, "title": title}, err
	case "archive":
		if !owner && (!in.Enabled || !channelVisible(tx, id, in.Topic, actor)) {
			return deny()
		}
		var check int
		if err = tx.QueryRow("SELECT 1 FROM discussion_topics WHERE space=? AND id=?", id, in.Topic).Scan(&check); err != nil {
			return nil, err
		}
		_, err = tx.Exec("INSERT INTO community_channels(topic,archived) VALUES(?,?) ON CONFLICT(topic) DO UPDATE SET archived=excluded.archived", in.Topic, in.Enabled)
	case "remove_post":
		var t int64
		if err = tx.QueryRow("SELECT topic FROM discussion_posts WHERE space=? AND id=?", id, in.Link).Scan(&t); err != nil {
			return nil, err
		}
		if !channelVisible(tx, id, t, actor) {
			return deny()
		}
		_, err = tx.Exec("INSERT OR IGNORE INTO community_removed VALUES(?)", in.Link)
	case "restrict", "kick":
		if in.Member <= 0 || in.Member == actor || in.Seconds < 0 || in.Seconds > 2419200 {
			return invalid()
		}
		var root int
		if err = tx.QueryRow("SELECT owner FROM discussion_spaces WHERE id=?", id).Scan(&root); err != nil {
			return nil, err
		}
		if root == in.Member || (!owner && extraProtected(tx, id, in.Member)) {
			return deny()
		}
		_, caps, e := discussionRoomPermissions(ctx, tx, id, in.Member, false)
		if e != nil {
			return nil, e
		}
		if !owner && caps&discussionProtectedCapabilities != 0 {
			return deny()
		}
		if in.Action == "kick" {
			_, err = tx.Exec("DELETE FROM discussion_members WHERE space=? AND member=?", id, in.Member)
		} else {
			_, err = tx.Exec("INSERT INTO community_limits VALUES(?,?,?) ON CONFLICT(space,member) DO UPDATE SET until_time=excluded.until_time", id, in.Member, now+int64(in.Seconds))
		}
	default:
		reject(w, 400, "invalid_space_action")
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return obj{"updated": true}, nil
}

func roleDetails(tx *sql.Tx, id, role int64, in discussionDirectoryInput) error {
	var c string
	var flags string
	err := tx.QueryRow("SELECT color,flags FROM community_roles WHERE role=?", role).Scan(&c, &flags)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if in.Color != "" {
		c = in.Color
	}
	if c == "" {
		c = "#99aab5"
	}
	if in.Extras != nil {
		flags = jsonString(in.Extras)
	} else if flags == "" {
		flags = "[]"
	}
	_, err = tx.Exec("INSERT OR REPLACE INTO community_roles VALUES(?,?,?)", role, c, flags)
	return err
}
func collectIDs(tx *sql.Tx, q string, args ...any) ([]int64, error) {
	rows, err := tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []int64{}
	for rows.Next() {
		var a int64
		if err = rows.Scan(&a); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}
func setMemberRoles(tx *sql.Tx, id int64, m int, roles []int64) error {
	var mask int
	for _, role := range roles {
		var bits int
		if err := tx.QueryRow("SELECT mask FROM discussion_named_roles WHERE space=? AND id=?", id, role).Scan(&bits); err != nil {
			return err
		}
		mask |= bits
	}
	if _, e := tx.Exec("DELETE FROM community_secondary WHERE space=? AND member=?", id, m); e != nil {
		return e
	}
	if _, e := tx.Exec("DELETE FROM discussion_role_links WHERE space=? AND member=?", id, m); e != nil {
		return e
	}
	if _, e := tx.Exec("INSERT INTO discussion_custom_permissions VALUES(?,?,?) ON CONFLICT(space,member) DO UPDATE SET mask=excluded.mask", id, m, mask); e != nil {
		return e
	}
	for i, role := range roles {
		stmt := "INSERT INTO discussion_role_links VALUES(?,?,?)"
		if i > 0 {
			stmt = "INSERT INTO community_secondary VALUES(?,?,?)"
		}
		if _, e := tx.Exec(stmt, id, m, role); e != nil {
			return e
		}
	}
	return nil
}
func roleMembers(w http.ResponseWriter, tx *sql.Tx, id int64, actor int, in discussionDirectoryInput, refresh bool) (any, error) {
	members := in.Members
	if refresh {
		ids, e := collectIDs(tx, "SELECT member FROM community_assignments WHERE space=? AND role=?", id, in.RoleID)
		if e != nil {
			return nil, e
		}
		members = nil
		for _, x := range ids {
			members = append(members, int(x))
		}
	} else if len(members) < 1 || len(members) > 30 {
		reject(w, 400, "invalid_role_batch")
		return nil, nil
	}
	for _, m := range members {
		if m == actor || m <= 0 {
			reject(w, 403, "invalid_role_member")
			return nil, nil
		}
		var check int
		if e := tx.QueryRow("SELECT member FROM discussion_members WHERE space=? AND member=?", id, m).Scan(&check); e != nil {
			return nil, e
		}
		roles, e := collectIDs(tx, "SELECT role FROM community_assignments WHERE space=? AND member=? ORDER BY role DESC", id, m)
		if e != nil {
			return nil, e
		}
		if !refresh {
			found := false
			list := []int64{}
			for _, r := range roles {
				if r == in.RoleID {
					found = true
					if !in.Enabled {
						continue
					}
				}
				list = append(list, r)
			}
			if !found {
				if !in.Enabled {
					reject(w, 409, "role_not_assigned")
					return nil, nil
				}
				list = append(list, in.RoleID)
			}
			roles = list
		}
		if e = setMemberRoles(tx, id, m, roles); e != nil {
			return nil, e
		}
	}
	return obj{"updated": true, "count": len(members)}, nil
}
func (s *service) communityRead(tx *sql.Tx, id int64, actor int, owner bool, out obj) error {
	now := s.stamp()
	can := func(flag string) bool { return owner || granted(tx, id, actor, flag) }
	flags := []string{}
	for _, k := range extraNames {
		if can(k) {
			flags = append(flags, k)
		}
	}
	out["extras"] = flags
	var delay, burst int
	var paused bool
	var icon string
	err := tx.QueryRow("SELECT delay,burst,paused,icon FROM community_config WHERE space=?", id).Scan(&delay, &burst, &paused, &icon)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	out["delay"] = delay
	out["burst"] = burst
	out["paused"] = paused
	out["icon"] = icon
	collect := func(field, q string, cols ...string) error {
		rows, e := tx.Query(q, id)
		if e != nil {
			return e
		}
		defer rows.Close()
		list := []obj{}
		for rows.Next() {
			v := make([]any, len(cols))
			dst := make([]any, len(cols))
			for i := range v {
				dst[i] = &v[i]
			}
			if e = rows.Scan(dst...); e != nil {
				return e
			}
			x := obj{}
			for i, k := range cols {
				x[k] = v[i]
			}
			list = append(list, x)
		}
		out[field] = list
		return rows.Err()
	}
	if err = collect("categories", "SELECT c.title FROM (SELECT space,title,rowid AS seq FROM community_categories WHERE space=?1 UNION ALL SELECT space,title,9999 FROM category_positions WHERE space=?1 AND title='') c LEFT JOIN category_positions p USING(space,title) ORDER BY coalesce(p.pos,999),c.seq", "title"); err != nil {
		return err
	}
	if can("view_audit") {
		if err = collect("audit", "SELECT actor,action,target,at,COALESCE((SELECT public_id FROM public_profile_ids WHERE profile_id=actor),''),CASE WHEN action IN ('ban','unban','permissions','role_assign','kick','restrict') THEN COALESCE((SELECT public_id FROM public_profile_ids WHERE profile_id=target),'') ELSE '' END FROM community_audit WHERE space=? ORDER BY id DESC LIMIT 100", "actor", "action", "target", "at", "actor_public_id", "target_public_id"); err != nil {
			return err
		}
	}
	if can("restrict_members") || owner {
		if err = collect("limits", "SELECT member,until_time FROM community_limits WHERE space=? AND until_time>"+strconv.FormatInt(now, 10), "member", "until"); err != nil {
			return err
		}
	}
	if owner || can("create_private") {
		if err = collect("role_options", "SELECT id,title FROM discussion_named_roles WHERE space=? ORDER BY id", "id", "title"); err != nil {
			return err
		}
	}
	if owner {
		if err = collect("assignments", "SELECT member,role FROM community_assignments WHERE space=? ORDER BY role DESC", "member", "role"); err != nil {
			return err
		}
		if err = collect("archived", "SELECT t.id,t.title FROM discussion_topics t JOIN community_channels c ON c.topic=t.id WHERE t.space=? AND c.archived=1", "id", "title"); err != nil {
			return err
		}
	}
	if can("list_invites") || can("revoke_invites") {
		rows, e := tx.Query("SELECT id,secret,expires,quota,used FROM community_links WHERE space=? ORDER BY CASE WHEN expires>? AND (quota=0 OR used<quota) THEN 0 ELSE 1 END,id DESC LIMIT 100", id, now)
		if e != nil {
			return e
		}
		defer rows.Close()
		list := []obj{}
		read := can("list_invites")
		for rows.Next() {
			var link, expires, quota, used int64
			var secret []byte
			if e = rows.Scan(&link, &secret, &expires, &quota, &used); e != nil {
				return e
			}
			state := "active"
			if expires <= now {
				state = "expired"
			} else if quota > 0 && used >= quota {
				state = "exhausted"
			}
			item := obj{"id": link, "expires": expires, "quota": quota, "used": used, "state": state}
			if read && state == "active" {
				code, e := s.openSecret(fmt.Sprintf("invite:%d", id), secret)
				if e != nil {
					return e
				}
				item["invite"] = string(code)
			}
			list = append(list, item)
		}
		if e = rows.Err(); e != nil {
			return e
		}
		out["invites"] = list
	}
	return nil
}
