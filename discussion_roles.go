package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// Keep individual permissions authoritative, including for older clients and on rollback.
const namedRoleSchema = `
CREATE TABLE IF NOT EXISTS discussion_named_roles (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 space INTEGER NOT NULL REFERENCES discussion_spaces(id) ON DELETE CASCADE,
 title TEXT NOT NULL, folded TEXT NOT NULL,
 mask INTEGER NOT NULL CHECK(mask BETWEEN 0 AND 511),
 revision INTEGER NOT NULL DEFAULT 1,
 UNIQUE(space,folded), UNIQUE(space,id)
);
CREATE TABLE IF NOT EXISTS discussion_role_links (
 space INTEGER NOT NULL, member INTEGER NOT NULL, role INTEGER NOT NULL,
 PRIMARY KEY(space,member),
 FOREIGN KEY(space,member) REFERENCES discussion_custom_permissions(space,member) ON DELETE CASCADE,
 FOREIGN KEY(space,role) REFERENCES discussion_named_roles(space,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS discussion_role_members ON discussion_role_links(space,role);
CREATE TRIGGER IF NOT EXISTS discussion_detach_individual AFTER UPDATE OF mask ON discussion_custom_permissions
BEGIN
 DELETE FROM discussion_role_links WHERE space=NEW.space AND member=NEW.member
 AND role IN (SELECT id FROM discussion_named_roles WHERE space=NEW.space AND mask<>NEW.mask);
END;
`

type namedRole struct {
	Color       string                      `json:"color"`
	Extras      []string                    `json:"extras"`
	ID          int64                       `json:"id"`
	Title       string                      `json:"title"`
	Revision    int64                       `json:"revision"`
	Assigned    int                         `json:"assigned"`
	Permissions *discussionCapabilitiesWire `json:"permissions"`
}

func namedRoles(ctx context.Context, tx *sql.Tx, room int64) ([]namedRole, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id, r.title, r.mask, r.revision, COUNT(l.member),coalesce((SELECT color FROM community_roles WHERE role=r.id),'#99aab5'),coalesce((SELECT flags FROM community_roles WHERE role=r.id),'[]')
 FROM discussion_named_roles r LEFT JOIN community_assignments l ON l.space=r.space AND l.role=r.id
 WHERE r.space=? GROUP BY r.id ORDER BY r.id`, room)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []namedRole{}
	for rows.Next() {
		var r namedRole
		var flags string
		var mask discussionCapabilities
		if err := rows.Scan(&r.ID, &r.Title, &mask, &r.Revision, &r.Assigned, &r.Color, &flags); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(flags), &r.Extras); err != nil {
			return nil, err
		}
		r.Permissions = mask.wire()
		list = append(list, r)
	}
	return list, rows.Err()
}

func changeNamedRole(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, room int64, actor int, in discussionDirectoryInput) (any, error) {
	roles, err := namedRoles(ctx, tx, room)
	if err != nil {
		return nil, err
	}
	var old *namedRole
	for i := range roles {
		if roles[i].ID == in.RoleID {
			old = &roles[i]
		}
	}
	if in.RoleID != 0 || in.Action != "role_save" {
		if old == nil {
			return nil, sql.ErrNoRows
		}
		if old.Revision != in.Revision {
			reject(w, 409, "space_role_changed")
			return nil, nil
		}
	}
	switch in.Action {
	case "role_members":
		return roleMembers(w, tx, room, actor, in, false)
	case "role_assign":
		if old == nil {
			return nil, sql.ErrNoRows
		}
		if _, e := tx.Exec("DELETE FROM community_secondary WHERE space=? AND member=?", room, in.Member); e != nil {
			return nil, e
		}
		// Grants always come from the stored revision.
		in.Permissions = old.Permissions
		member, err := discussionUpdateCapabilities(w, ctx, tx, room, actor, true, discussionAllCapabilities, in)
		if err != nil || member == nil {
			return member, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO discussion_role_links(space,member,role) VALUES(?,?,?)
  ON CONFLICT(space,member) DO UPDATE SET role=excluded.role`, room, in.Member, old.ID)
		return member, err
	case "role_delete":
		if old.Assigned != 0 {
			reject(w, 409, "space_role_in_use")
			return nil, nil
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM discussion_named_roles WHERE space=? AND id=?", room, old.ID)
	case "role_save":
		if in.Color != "" && !regexp.MustCompile("^#[a-fA-F0-9]{6}$").MatchString(in.Color) || len(in.Extras) > len(extraNames) {
			reject(w, 400, "invalid_role_options")
			return nil, nil
		}
		for _, f := range in.Extras {
			if !slices.Contains(extraNames, f) {
				reject(w, 400, "unknown_role_permission")
				return nil, nil
			}
		}
		if in.Title == nil || in.Permissions == nil {
			reject(w, 400, "invalid_space_role")
			return nil, nil
		}
		title, ok := discussionText(*in.Title, 32, 128, false)
		mask := in.Permissions.mask()
		folded := strings.ToLower(title)
		if !ok || folded == "владелец" || folded == "owner" || folded == "заблокирован" ||
			(mask&(discussionCapManageMembers|discussionCapBanMembers) != 0 && !mask.has(discussionCapListMembers)) {
			reject(w, 400, "invalid_space_role")
			return nil, nil
		}
		for _, role := range roles {
			if role.ID != in.RoleID && strings.EqualFold(role.Title, title) {
				reject(w, 409, "space_role_duplicate")
				return nil, nil
			}
		}
		if old == nil {
			if len(roles) >= 32 {
				reject(w, 409, "space_roles_limit")
				return nil, nil
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO discussion_named_roles(space,title,folded,mask) VALUES(?,?,?,?)", room, title, folded, mask)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE discussion_named_roles SET title=?,folded=?,mask=?,revision=revision+1 WHERE space=? AND id=?`, title, folded, mask, room, old.ID)
			if err == nil {
				_, err = roleMembers(w, tx, room, actor, in, true)
			}
		}
		if err == nil {
			var roleID int64
			if err = tx.QueryRow("SELECT id FROM discussion_named_roles WHERE space=? AND folded=?", room, folded).Scan(&roleID); err == nil {
				err = roleDetails(tx, room, roleID, in)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	roles, err = namedRoles(ctx, tx, room)
	return map[string]any{"roles": roles}, err
}
