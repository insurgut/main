package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
)

func resolveDiscussionPublicMembers(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, in *discussionDirectoryInput) bool {
	resolve := func(raw string) (int, bool) {
		id, ok := normalizePublicProfileID(raw)
		if !ok {
			reject(w, 400, "invalid_space_option")
			return 0, false
		}
		var member int
		err := tx.QueryRowContext(ctx, "SELECT profile_id FROM public_profile_ids WHERE public_id=?", id).Scan(&member)
		if errors.Is(err, sql.ErrNoRows) {
			reject(w, 404, "space_member_unknown")
			return 0, false
		}
		if err != nil {
			internal(w, err)
			return 0, false
		}
		return member, true
	}
	if in.MemberPublicID != "" {
		switch in.Action {
		case "permissions", "ban", "unban", "role_assign", "kick", "restrict":
		default:
			reject(w, 400, "invalid_space_option")
			return false
		}
		member, ok := resolve(in.MemberPublicID)
		if !ok {
			return false
		}
		if in.Member != 0 && in.Member != member {
			reject(w, 400, "invalid_space_option")
			return false
		}
		in.Member = member
	}
	if len(in.MemberIDs) > 0 {
		if (in.Action != "role_members" && in.Action != "channel") || len(in.MemberIDs) > 100 {
			reject(w, 400, "invalid_space_option")
			return false
		}
		members := make([]int, 0, len(in.MemberIDs))
		for _, raw := range in.MemberIDs {
			member, ok := resolve(raw)
			if !ok {
				return false
			}
			if slices.Contains(members, member) {
				reject(w, 400, "invalid_space_option")
				return false
			}
			members = append(members, member)
		}
		if len(in.Members) > 0 {
			if len(in.Members) != len(members) {
				reject(w, 400, "invalid_space_option")
				return false
			}
			for _, member := range members {
				if !slices.Contains(in.Members, member) {
					reject(w, 400, "invalid_space_option")
					return false
				}
			}
		}
		in.Members = members
	}
	return true
}
