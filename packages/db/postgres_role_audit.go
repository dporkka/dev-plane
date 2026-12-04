package db

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"strings"
)

//go:embed postgres/dispatch_role_audit.sql
var dispatchRoleAuditSQL string

// AuditPostgresDispatchRole is a read-only, conservative deployment preflight
// for the public-schema PostgreSQL 18 dispatch pilot. Legacy logins may not
// mutate authority tables; controllers may not own, truncate, delete, grant
// privileges or change schema. Every reachable membership is checked even
// if it is SET-only. This is not an ACL installer or complete database audit.
func (db *DB) AuditPostgresDispatchRole(ctx context.Context, role, kind string) ([]string, error) {
	if db == nil || db.Driver != "postgres" || role == "" || strings.TrimSpace(role) != role || (kind != "legacy" && kind != "controller") {
		return nil, errors.New("invalid dispatch role audit")
	}
	tx, e := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var version int
	var present bool
	if e = tx.QueryRowContext(ctx, "SELECT current_setting('server_version_num')::integer,EXISTS(SELECT 1 FROM pg_catalog.pg_roles WHERE rolname=$1)", role).Scan(&version, &present); e != nil {
		return nil, e
	}
	if version < 180000 || !present {
		return nil, errors.New("unsupported PostgreSQL version or unknown audit role")
	}
	rows, e := tx.QueryContext(ctx, dispatchRoleAuditSQL, role, kind)
	if e != nil {
		return nil, e
	}
	findings := []string{}
	for rows.Next() {
		var finding string
		if e = rows.Scan(&finding); e != nil {
			rows.Close()
			return nil, e
		}
		findings = append(findings, finding)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return findings, nil
}
