package main

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
)

func cityClaimTaken(ctx context.Context, tx *sql.Tx, name, owner string, read func(string) ([]byte, error)) (bool, error) {
	k := catalogKey(name)
	p, ok, err := findCatalogPlace(k, "", read)
	if err != nil || !ok || p.id == "0" {
		return false, err
	}
	// Check only variants that actually resolve to this city. A homonym belonging
	// to another city must not reserve this one. Efficient expression indexes
	// also cover handles with middle underscores and revoked (reserved) aliases.
	in := make([]string, 0, len(p.variants))
	args := []any{owner}
	for _, spelling := range p.variants {
		q, found, err := findCatalogPlace(spelling, "", read)
		if err != nil {
			return false, err
		}
		if found && q.id == p.id {
			args = append(args, spelling)
			in = append(in, "?")
		}
	}
	if len(in) == 0 {
		return false, nil
	}
	placeholders := strings.Join(in, ",")
	args = append(args, owner)
	args = append(args, args[1:1+len(in)]...)
	var found bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(
   SELECT 1 FROM accounts WHERE name<>? AND replace(name,'_','') IN (`+placeholders+`)
 ) OR EXISTS(
   SELECT 1 FROM username_aliases a JOIN profiles p ON p.id=a.profile_id
   WHERE p.owner<>? AND replace(a.alias,'_','') IN (`+placeholders+`)
 )`, args...).Scan(&found)
	return found, err
}

func allowCityClaim(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, name, owner string) bool {
	if !cityDataEnabled {
		return true
	}
	taken, err := cityClaimTaken(ctx, tx, name, owner, embeddedGeography)
	if err != nil {
		internal(w, err)
		return false
	}
	if taken {
		write(w, http.StatusConflict, map[string]string{
			"error":   "username_unavailable",
			"reason":  "city_username_taken",
			"message": "Имя этого города уже занято.",
		})
		return false
	}
	return true
}
