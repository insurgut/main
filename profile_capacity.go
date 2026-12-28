package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
)

const maxInternalProfileID = 99999999
const legacyProfileCheck = "CHECK(id BETWEEN 100 AND 999)"
const currentProfileCheck = "CHECK(id BETWEEN 100 AND 99999999)"

func parseInternalProfileID(raw string) (int64, bool) {
	if len(raw) < 3 || len(raw) > 8 || raw[0] == '0' {
		return 0, false
	}
	for i := range raw {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false
		}
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id >= 100 && id <= maxInternalProfileID
}

func migrateProfileCapacity(ctx context.Context, db *sql.DB) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var definition string
	if err = conn.QueryRowContext(ctx, "SELECT sql FROM sqlite_schema WHERE type='table' AND name='profiles'").Scan(&definition); err != nil {
		return err
	}
	if strings.Contains(definition, currentProfileCheck) {
		return nil
	}
	if !strings.Contains(definition, legacyProfileCheck) {
		return errors.New("unknown profiles schema; refusing unsafe migration")
	}
	var foreignKeys, legacyAlter int
	if err = conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		return err
	}
	if err = conn.QueryRowContext(ctx, "PRAGMA legacy_alter_table").Scan(&legacyAlter); err != nil {
		return err
	}
	if foreignKeys != 1 {
		return errors.New("profile migration requires foreign keys enabled")
	}
	if _, err = conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	defer func() {
		restoreCtx := context.Background()
		_, restoreLegacy := conn.ExecContext(restoreCtx, fmt.Sprintf("PRAGMA legacy_alter_table=%d", legacyAlter))
		_, restoreForeign := conn.ExecContext(restoreCtx, "PRAGMA foreign_keys=ON")
		var enabled int
		verification := conn.QueryRowContext(restoreCtx, "PRAGMA foreign_keys").Scan(&enabled)
		if enabled != 1 && verification == nil {
			verification = errors.New("foreign keys were not restored")
		}
		err = errors.Join(err, restoreLegacy, restoreForeign, verification)
	}()
	if _, err = conn.ExecContext(ctx, "PRAGMA legacy_alter_table=ON"); err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var objects []string
	rows, err := tx.QueryContext(ctx, "SELECT sql FROM sqlite_schema WHERE tbl_name='profiles' AND type IN ('index','trigger') AND sql IS NOT NULL")
	if err != nil {
		return err
	}
	for rows.Next() {
		var statement string
		if err = rows.Scan(&statement); err != nil {
			rows.Close()
			return err
		}
		objects = append(objects, statement)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}

	// Reuse the exact original table definition (including all constraints/defaults).
	// Changing only the table name and ID range preserves the stored column layout.
	create := strings.Replace(definition, "CREATE TABLE profiles ", "CREATE TABLE profiles_v0719 ", 1)
	if create == definition {
		return errors.New("unexpected profiles table definition")
	}
	create = strings.Replace(create, legacyProfileCheck, currentProfileCheck, 1)
	if _, err = tx.ExecContext(ctx, create); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO profiles_v0719 SELECT * FROM profiles"); err != nil {
		return err
	}
	var before, after int64
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM profiles").Scan(&before); err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM profiles_v0719").Scan(&after); err != nil {
		return err
	}
	if before != after {
		return errors.New("profile migration row count mismatch")
	}
	if _, err = tx.ExecContext(ctx, "DROP TABLE profiles"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "ALTER TABLE profiles_v0719 RENAME TO profiles"); err != nil {
		return err
	}
	for _, statement := range objects {
		if _, err = tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	check, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	violations := check.Next()
	err = check.Err()
	check.Close()
	if err != nil {
		return err
	}
	if violations {
		return errors.New("profile migration would violate foreign key constraints")
	}
	return tx.Commit()
}

func (s *service) profileIDByAddress(ctx context.Context, raw string) (int64, error) {
	if id, ok := parseInternalProfileID(raw); ok {
		return id, nil
	}
	id, ok := normalizePublicProfileID(raw)
	if !ok {
		return 0, errInvalidPublicProfileID
	}
	var numeric int64
	err := s.db.QueryRowContext(ctx, "SELECT profile_id FROM public_profile_ids WHERE public_id=?", id).Scan(&numeric)
	return numeric, err
}

func prepareProfileCapacity(ctx context.Context, db *sql.DB) (int, error) {
	if err := migrateProfileCapacity(ctx, db); err != nil {
		var definition string
		var foreignKeys int
		schemaErr := db.QueryRowContext(ctx, "SELECT sql FROM sqlite_schema WHERE name='profiles'").Scan(&definition)
		fkErr := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys)
		if schemaErr == nil && fkErr == nil && foreignKeys == 1 && strings.Contains(definition, legacyProfileCheck) {
			log.Printf("profile capacity migration deferred: %v", err)
			return 999, nil
		}
		return 0, errors.Join(err, schemaErr, fkErr)
	}
	return maxInternalProfileID, nil
}
