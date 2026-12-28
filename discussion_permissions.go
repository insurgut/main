package main

import (
	"context"
	"database/sql"
	"net/http"
)

const discussionCustomPermissionsSchema = `
CREATE TABLE IF NOT EXISTS discussion_custom_permissions (
 space INTEGER NOT NULL,
 member INTEGER NOT NULL,
 mask INTEGER NOT NULL CHECK(mask BETWEEN 0 AND 511),
 PRIMARY KEY(space,member),
 FOREIGN KEY(space,member) REFERENCES discussion_members(space,member) ON DELETE CASCADE
);
`

type discussionCapabilities uint16

const (
	discussionCapSend discussionCapabilities = 1 << iota
	discussionCapAnnouncements
	discussionCapCreateTopics
	discussionCapEditTopics
	discussionCapListMembers
	discussionCapManageMembers
	discussionCapBanMembers
	discussionCapSettings
	discussionCapEphemeral
	discussionAllCapabilities       = (discussionCapEphemeral << 1) - 1
	discussionProtectedCapabilities = discussionCapManageMembers | discussionCapBanMembers | discussionCapSettings
)

type discussionCapabilitiesWire struct {
	Send          bool `json:"send_messages"`
	Announcements bool `json:"post_announcements"`
	CreateTopics  bool `json:"create_topics"`
	EditTopics    bool `json:"edit_topics"`
	ListMembers   bool `json:"list_members"`
	ManageMembers bool `json:"manage_members"`
	BanMembers    bool `json:"ban_members"`
	Settings      bool `json:"manage_settings"`
	Ephemeral     bool `json:"send_ephemeral"`
}

func (m discussionCapabilities) has(c discussionCapabilities) bool { return m&c == c }
func (m discussionCapabilities) wire() *discussionCapabilitiesWire {
	return &discussionCapabilitiesWire{
		Send: m.has(discussionCapSend), Announcements: m.has(discussionCapAnnouncements),
		CreateTopics: m.has(discussionCapCreateTopics), EditTopics: m.has(discussionCapEditTopics),
		ListMembers: m.has(discussionCapListMembers), ManageMembers: m.has(discussionCapManageMembers),
		BanMembers: m.has(discussionCapBanMembers), Settings: m.has(discussionCapSettings),
		Ephemeral: m.has(discussionCapEphemeral),
	}
}
func (w discussionCapabilitiesWire) mask() discussionCapabilities {
	var m discussionCapabilities
	for i, enabled := range []bool{w.Send, w.Announcements, w.CreateTopics, w.EditTopics, w.ListMembers,
		w.ManageMembers, w.BanMembers, w.Settings, w.Ephemeral} {
		if enabled {
			m |= 1 << i
		}
	}
	return m
}
func discussionLegacyCapabilities(role string) discussionCapabilities {
	switch role {
	case "owner":
		return discussionAllCapabilities
	case "moderator":
		return discussionCapSend | discussionCapCreateTopics | discussionCapEditTopics
	case "writer":
		return discussionCapSend | discussionCapCreateTopics
	default:
		return 0
	}
}
func discussionEffectivePermissions(role string, custom sql.NullInt64) (string, discussionCapabilities) {
	if role == "owner" || role == "banned" || !custom.Valid {
		return role, discussionLegacyCapabilities(role)
	}
	mask := discussionCapabilities(custom.Int64)
	if custom.Int64 < 0 || mask > discussionAllCapabilities || int64(mask) != custom.Int64 {
		return "custom", 0
	}
	return "custom", mask
}
func discussionRoomPermissions(ctx context.Context, q discussionQuery, space int64, actor int, owner bool) (string, discussionCapabilities, error) {
	if owner {
		return "owner", discussionAllCapabilities, nil
	}
	var role string
	var custom sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(r.role,'writer'), c.mask FROM discussion_members m
 LEFT JOIN discussion_member_roles r ON r.space=m.space AND r.member=m.member
 LEFT JOIN discussion_custom_permissions c ON c.space=m.space AND c.member=m.member
 WHERE m.space=? AND m.member=? AND NOT EXISTS(SELECT 1 FROM discussion_bans b WHERE b.space=m.space AND b.member=m.member)`,
		space, actor).Scan(&role, &custom)
	if err != nil {
		return "", 0, err
	}
	role, caps := discussionEffectivePermissions(role, custom)
	return role, caps, nil
}
func discussionCapabilitiesFor(ctx context.Context, q discussionQuery, space int64, actor int, owner bool) (discussionCapabilities, error) {
	_, caps, err := discussionRoomPermissions(ctx, q, space, actor, owner)
	return caps, err
}
func discussionRequireCapability(w http.ResponseWriter, ctx context.Context, q discussionQuery, space int64, actor int, owner bool, want discussionCapabilities, denial string) bool {
	caps, err := discussionCapabilitiesFor(ctx, q, space, actor, owner)
	if err != nil {
		discussionError(w, err)
		return false
	}
	if !caps.has(want) {
		reject(w, 403, denial)
		return false
	}
	return true
}
func discussionCanEditTarget(owner bool, actor, target int, targetRole string, actorCaps, targetCaps discussionCapabilities) bool {
	if actor == target || targetRole == "owner" || targetRole == "banned" {
		return false
	}
	return owner || (actorCaps.has(discussionCapManageMembers|discussionCapListMembers) &&
		actorCaps.has(targetCaps) && targetCaps&discussionProtectedCapabilities == 0)
}
func discussionCanBanTarget(owner bool, actor, target int, targetRole string, actorCaps, targetCaps discussionCapabilities) bool {
	if actor == target || targetRole == "owner" {
		return false
	}
	if owner {
		return true
	}
	return targetRole != "banned" && actorCaps.has(discussionCapBanMembers|discussionCapListMembers) &&
		actorCaps.has(targetCaps) && targetCaps&discussionProtectedCapabilities == 0
}
func discussionUpdateCapabilities(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, room int64, actor int, owner bool, actorCaps discussionCapabilities, in discussionDirectoryInput) (any, error) {
	if in.Member < 1 || in.Member == actor || in.Permissions == nil {
		reject(w, 400, "invalid_space_permissions")
		return nil, nil
	}
	want := in.Permissions.mask()
	if want&(discussionCapManageMembers|discussionCapBanMembers) != 0 && !want.has(discussionCapListMembers) {
		reject(w, 400, "space_permissions_list_required")
		return nil, nil
	}
	var realOwner int
	if err := tx.QueryRowContext(ctx, `SELECT owner FROM discussion_spaces WHERE id=?`, room).Scan(&realOwner); err != nil {
		return nil, err
	}
	role, targetCaps, err := discussionRoomPermissions(ctx, tx, room, in.Member, in.Member == realOwner)
	if err != nil {
		return nil, err
	}
	if !discussionCanEditTarget(owner, actor, in.Member, role, actorCaps, targetCaps) ||
		(!owner && (!actorCaps.has(want) || want&discussionProtectedCapabilities != 0)) {
		reject(w, 403, "space_permissions_ceiling")
		return nil, nil
	}
	out := discussionDirectoryMember{ID: in.Member, Role: "custom", Permissions: want.wire(),
		CanEditPermissions: true, CanBan: discussionCanBanTarget(owner, actor, in.Member, "custom", actorCaps, want)}
	if err = tx.QueryRowContext(ctx, `SELECT owner,COALESCE((SELECT public_id FROM public_profile_ids WHERE profile_id=profiles.id),'') FROM profiles WHERE id=?`, in.Member).Scan(&out.Username, &out.PublicID); err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO discussion_custom_permissions(space,member,mask) VALUES(?,?,?)
 ON CONFLICT(space,member) DO UPDATE SET mask=excluded.mask`, room, in.Member, want)
	if err != nil {
		return nil, err
	}
	return out, nil
}
func discussionAllowBan(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, room int64, actor int, owner bool, caps discussionCapabilities, in discussionDirectoryInput) (bool, error) {
	if owner {
		return true, nil
	}
	if in.Action == "unban" || !caps.has(discussionCapBanMembers|discussionCapListMembers) {
		reject(w, 403, "space_ban_forbidden")
		return false, nil
	}
	var realOwner int
	if err := tx.QueryRowContext(ctx, `SELECT owner FROM discussion_spaces WHERE id=?`, room).Scan(&realOwner); err != nil {
		return false, err
	}
	role, targetCaps, err := discussionRoomPermissions(ctx, tx, room, in.Member, in.Member == realOwner)
	if err != nil {
		return false, err
	}
	if !discussionCanBanTarget(false, actor, in.Member, role, caps, targetCaps) {
		reject(w, 403, "space_ban_forbidden")
		return false, nil
	}
	return true, nil
}

type discussionRecipient struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	PublicID string `json:"public_id,omitempty"`
}

func discussionListRecipients(ctx context.Context, tx *sql.Tx, room int64, actor int, after int64) ([]discussionRecipient, int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT p.id,p.owner,COALESCE((SELECT public_id FROM public_profile_ids WHERE profile_id=p.id),'') FROM discussion_members m JOIN profiles p ON p.id=m.member
 WHERE m.space=? AND p.id>? AND p.id<>?
 AND NOT EXISTS(SELECT 1 FROM discussion_bans b WHERE b.space=m.space AND b.member=m.member)
 AND NOT EXISTS(SELECT 1 FROM profile_blocks b WHERE (b.owner=? AND b.blocked=p.id) OR (b.owner=p.id AND b.blocked=?))
 ORDER BY p.id LIMIT 51`, room, after, actor, actor, actor)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []discussionRecipient{}
	for rows.Next() {
		if len(out) == 50 {
			return out, out[49].ID, nil
		}
		var r discussionRecipient
		if err = rows.Scan(&r.ID, &r.Username, &r.PublicID); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, 0, rows.Err()
}
