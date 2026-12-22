package assurance

import (
	"context"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("记录不存在")

type ConflictError struct{ Detail string }

func (e *ConflictError) Error() string { return e.Detail }

type RevisionError struct{ Current int64 }

func (e *RevisionError) Error() string {
	return fmt.Sprintf("工作区已有更新，请刷新后再保存。当前版本：%d", e.Current)
}

type PrepareChange func(action string, payload, current Object) (Object, error)
type Repository struct {
	db       *sql.DB
	vault    cipher.AEAD
	dataPath string
	// TaraImport bounds workbook imports; NewRepository sets DefaultTaraImportLimits.
	TaraImport TaraImportLimits
}

func NewRepository(path string) (*Repository, error) {
	if path == "" {
		return nil, fmt.Errorf("数据库路径不能为空")
	}
	var dsn string
	if path == ":memory:" {
		dsn = "file:" + Identity("memory") + "?mode=memory&cache=shared&_txlock=immediate&_busy_timeout=5000"
	} else {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if err = mkdirAllPrivate(filepath.Dir(abs)); err != nil {
			return nil, err
		}
		if f, err := createPrivateFile(abs); err == nil {
			if err = f.Close(); err != nil {
				return nil, err
			}
		} else if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if err = restrictFile(abs); err != nil {
			return nil, err
		}
		dsn = sqliteFileURI(abs, url.Values{"_txlock": {"immediate"}, "_busy_timeout": {"5000"}})
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	schema := `PRAGMA journal_mode=WAL;
 CREATE TABLE IF NOT EXISTS workspaces (id TEXT PRIMARY KEY, body TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS journal (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, revision INTEGER NOT NULL,
 action TEXT NOT NULL, at TEXT NOT NULL, body TEXT NOT NULL, UNIQUE(workspace_id,revision));
 CREATE TABLE IF NOT EXISTS receipts (workspace_id TEXT NOT NULL, request_id TEXT NOT NULL,
 fingerprint TEXT NOT NULL, body TEXT NOT NULL, PRIMARY KEY(workspace_id,request_id));
 CREATE TABLE IF NOT EXISTS baselines (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, body TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS creation_receipts (request_id TEXT PRIMARY KEY, fingerprint TEXT NOT NULL,
 workspace_id TEXT NOT NULL, body TEXT NOT NULL);` + taraSourceSchema
	if _, err = db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	r := &Repository{db: db, TaraImport: DefaultTaraImportLimits()}
	if err = r.initPlatform(path); err != nil {
		db.Close()
		return nil, err
	}
	if err = r.upgrade(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return r, nil
}

// Upgrades rewrite data that earlier versions stored: Upgrades[i] takes a database from
// user_version i to i+1, and NewRepository applies the ones a database lacks in one transaction.
// Append to it; never reorder or remove.
var Upgrades = []func(context.Context, *sql.Tx) error{detachStoredTaraSources}

func (r *Repository) upgrade(ctx context.Context) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version >= len(Upgrades) {
		return nil
	}
	for ; version < len(Upgrades); version++ {
		if err = Upgrades[version](ctx, tx); err != nil {
			return fmt.Errorf("数据库升级到第 %d 版失败：%w", version+1, err)
		}
	}
	if _, err = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version=%d", version)); err != nil {
		return err
	}
	return tx.Commit()
}
func (r *Repository) Close() error { return r.db.Close() }
func repoNumber(v any) (int64, error) {
	switch x := v.(type) {
	case json.Number:
		return x.Int64()
	case int:
		return int64(x), nil
	case int64:
		return x, nil
	case float64:
		if x == float64(int64(x)) {
			return int64(x), nil
		}
	}
	return 0, fmt.Errorf("无效修订号")
}
func repoBody(v any) (string, error) { b, err := CanonicalJSON(v); return string(b), err }
func readObject(row *sql.Row) (Object, error) {
	var raw string
	if err := row.Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return DecodeJSON([]byte(raw))
}
func (r *Repository) Get(ctx context.Context, key string) (Object, error) {
	return readObject(r.db.QueryRowContext(ctx, "SELECT body FROM workspaces WHERE id=?", key))
}
func (r *Repository) List(ctx context.Context, offset, limit int) ([]Object, int, error) {
	if offset < 0 || limit < 1 || limit > 100 {
		return nil, 0, &ValidationError{Detail: "分页范围无效"}
	}
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM workspaces").Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, "SELECT body FROM workspaces ORDER BY rowid DESC LIMIT ? OFFSET ?", limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	result := []Object{}
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return nil, 0, err
		}
		ws, e := DecodeJSON([]byte(raw))
		if e != nil {
			return nil, 0, e
		}
		item := Object{}
		for _, k := range []string{"id", "title", "description", "revision", "updated_at"} {
			item[k] = ws[k]
		}
		for _, k := range []string{"assets", "scenarios", "baselines"} {
			item[k] = repoListLen(ws[k])
		}
		result = append(result, item)
	}
	return result, total, rows.Err()
}
func repoListLen(v any) int {
	switch a := v.(type) {
	case []any:
		return len(a)
	case []Object:
		return len(a)
	}
	return 0
}
func validateIdempotency(key string) error {
	if len(key) < 8 || len(key) > 100 {
		return &ValidationError{Detail: "Idempotency-Key 长度必须为 8–100 个字符"}
	}
	for _, c := range key {
		if c < 33 || c > 126 {
			return &ValidationError{Detail: "Idempotency-Key 必须为可见 ASCII 字符"}
		}
	}
	return nil
}
func (r *Repository) Create(ctx context.Context, title, description, key string) (Object, bool, error) {
	if err := validateIdempotency(key); err != nil {
		return nil, false, err
	}
	title = strings.TrimSpace(title)
	description = strings.TrimSpace(description)
	if title == "" || utf8.RuneCountInString(title) > 200 || utf8.RuneCountInString(description) > 4000 {
		return nil, false, &ValidationError{Detail: "项目名称须为 1–200 字，说明最多 4000 字"}
	}
	fp := Digest(Object{"title": title, "description": description})
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	var oldFP, raw string
	err = tx.QueryRowContext(ctx, "SELECT fingerprint,body FROM creation_receipts WHERE request_id=?", key).Scan(&oldFP, &raw)
	if err == nil {
		if oldFP != fp {
			return nil, false, &ConflictError{Detail: "同一请求标识对应了不同内容，请使用新的 Idempotency-Key"}
		}
		ws, e := DecodeJSON([]byte(raw))
		return ws, true, e
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	ws := NewWorkspace(title, description)
	body, err := repoBody(ws)
	if err != nil {
		return nil, false, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO workspaces(id,body) VALUES(?,?)", ws["id"], body); err != nil {
		return nil, false, err
	}
	if user, ok := ctx.Value(principalContextKey{}).(map[string]any); ok {
		role := dStr(user["role"])
		if role == "admin" {
			role = "reviewer"
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO enterprise_members(workspace_id,user_id,role) VALUES(?,?,?)", ws["id"], user["id"], role); err != nil {
			return nil, false, err
		}
	}
	if err = repoEvent(ctx, tx, ws, "open-workspace", Object{"title": title}); err != nil {
		return nil, false, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO creation_receipts(request_id,fingerprint,workspace_id,body) VALUES(?,?,?,?)", key, fp, ws["id"], body); err != nil {
		return nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return ws, false, nil
}
func repoEvent(ctx context.Context, tx *sql.Tx, ws Object, action string, details Object) error {
	if user, ok := ctx.Value(principalContextKey{}).(map[string]any); ok {
		details = Clone(details)
		details["actor"] = user["id"]
	}
	body, err := repoBody(details)
	if err != nil {
		return err
	}
	revision, err := repoNumber(ws["revision"])
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO journal(id,workspace_id,revision,action,at,body) VALUES(?,?,?,?,?,?)", Identity("event"), ws["id"], revision, action, Stamp(), body)
	return err
}
func (r *Repository) Change(ctx context.Context, key string, expected int64, requestID, action string, payload Object, prepare PrepareChange) (Object, bool, error) {
	if err := validateIdempotency(requestID); err != nil {
		return nil, false, err
	}
	if expected < 0 {
		return nil, false, &ValidationError{Detail: "修订号不能为负数"}
	}
	fp := Digest(Object{"action": action, "payload": payload})
	effective := payload
	if action == "import-tara" {
		// Read the workbook before the write transaction, which holds the database's only
		// connection: every other request would wait for the parse.
		var err error
		if effective, err = ResolveTaraImport(payload, r.TaraImport); err != nil {
			return nil, false, err
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	var oldFP, raw string
	err = tx.QueryRowContext(ctx, "SELECT fingerprint,body FROM receipts WHERE workspace_id=? AND request_id=?", key, requestID).Scan(&oldFP, &raw)
	if err == nil {
		result, e := DecodeJSON([]byte(raw))
		if e != nil {
			return nil, false, e
		}
		matches := oldFP == fp
		if !matches {
			rev, e := repoNumber(result["revision"])
			if e != nil {
				return nil, false, e
			}
			legacy := func(p Object) string {
				return Digest(Object{"request_id": requestID, "expected_revision": rev - 1, "action": action, "payload": p})
			}
			matches = oldFP == legacy(payload)
			if !matches && prepare != nil && action == "apply-reference-selection" {
				p, e := prepare(action, Clone(payload), Clone(result))
				if e == nil {
					matches = oldFP == legacy(p)
				}
			}
		}
		if !matches {
			return nil, false, &ConflictError{Detail: "同一请求标识对应了不同内容，请使用新的 Idempotency-Key"}
		}
		return result, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	ws, err := readObject(tx.QueryRowContext(ctx, "SELECT body FROM workspaces WHERE id=?", key))
	if err != nil {
		return nil, false, err
	}
	revision, err := repoNumber(ws["revision"])
	if err != nil {
		return nil, false, err
	}
	if revision != expected {
		return nil, false, &RevisionError{Current: revision}
	}
	if collection := map[string]string{"record-asset": "assets", "record-scenario": "scenarios", "specify-requirement": "requirements", "delete-asset": "assets", "delete-damage": "damage_scenarios", "delete-scenario": "scenarios", "delete-requirement": "requirements", "delete-goal": "security_goals"}[action]; collection != "" {
		if id, supplied := payload["id"].(string); supplied && id != "" {
			found := false
			for _, raw := range dList(ws[collection]) {
				if row, ok := raw.(map[string]any); ok && row["id"] == id {
					found = true
					break
				}
			}
			if !found {
				return nil, false, ErrNotFound
			}
		}
	}
	effective = Clone(effective)
	if prepare != nil {
		effective, err = prepare(action, effective, Clone(ws))
		if err != nil {
			return nil, false, err
		}
	}
	before := Clone(ws)
	next, entityID, err := Apply(ws, action, effective)
	if err != nil {
		return nil, false, err
	}
	if action == "import-tara" {
		if err = detachTaraSource(ctx, tx, next); err != nil {
			return nil, false, err
		}
	}
	body, err := repoBody(next)
	if err != nil {
		return nil, false, err
	}
	var deletionCheckpoint Object
	if collection := deletionCollections[action]; collection != "" || action == "discard-treatment-draft" {
		kind := map[string]string{"assets": "asset", "damage_scenarios": "damage", "scenarios": "scenario", "requirements": "requirement", "security_goals": "goal"}[collection]
		recordID := effective["id"]
		if action == "discard-treatment-draft" {
			collection, kind, recordID = "scenarios", "scenario", effective["scenario_id"]
		}
		record, _ := dFind(dList(before[collection]), recordID)
		name := assetText(reportActions[action]+"前 · "+workProductDependencyLabel(before, kind, record), 200)
		actor := "本地管理员"
		if user, ok := ctx.Value(principalContextKey{}).(map[string]any); ok && dStr(user["id"]) != "" {
			actor = dStr(user["id"])
		}
		deletionCheckpoint, err = checkpointInTx(ctx, tx, before, name, actor)
		if err != nil {
			return nil, false, err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE workspaces SET body=? WHERE id=?", body, key); err != nil {
		return nil, false, err
	}
	eventPayload := effective
	if action == "import-tara" {
		eventPayload = taraSummary(next)
	}
	eventDetails := Object{"payload": eventPayload, "entity_id": entityID}
	if deletionCheckpoint != nil {
		eventDetails["checkpoint_id"] = deletionCheckpoint["id"]
	}
	if err = repoEvent(ctx, tx, next, action, eventDetails); err != nil {
		return nil, false, err
	}
	if action == "seal-baseline" {
		old, err := repoBody(before)
		if err != nil {
			return nil, false, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO baselines(id,workspace_id,body) VALUES(?,?,?)", entityID, key, old); err != nil {
			return nil, false, err
		}
	}
	result := Object{"workspace_id": key, "revision": next["revision"], "entity_id": entityID}
	if deletionCheckpoint != nil {
		result["checkpoint_id"] = deletionCheckpoint["id"]
	}
	if action == "replace-architecture" {
		result["asset_sync"] = architectureAssetSummary(before, next)
	}
	if action == "import-tara" {
		result["import_summary"] = taraSummary(next)
	}
	receipt, err := repoBody(result)
	if err != nil {
		return nil, false, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO receipts(workspace_id,request_id,fingerprint,body) VALUES(?,?,?,?)", key, requestID, fp, receipt); err != nil {
		return nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return result, false, nil
}
func (r *Repository) Baseline(ctx context.Context, key, id string) (Object, error) {
	return readObject(r.db.QueryRowContext(ctx, "SELECT body FROM baselines WHERE id=? AND workspace_id=?", id, key))
}
func (r *Repository) Events(ctx context.Context, key string, offset, limit int) ([]Object, int, error) {
	if offset < 0 || limit < 1 || limit > 100 {
		return nil, 0, &ValidationError{Detail: "分页范围无效"}
	}
	if _, err := r.Get(ctx, key); err != nil {
		return nil, 0, err
	}
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM journal WHERE workspace_id=?", key).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, "SELECT id,workspace_id,revision,action,at,body FROM journal WHERE workspace_id=? ORDER BY revision DESC LIMIT ? OFFSET ?", key, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out, err := repoReadEvents(rows)
	return out, total, err
}
func repoReadEvents(rows *sql.Rows) ([]Object, error) {
	out := []Object{}
	for rows.Next() {
		var id, key, action, at, raw string
		var revision int64
		if err := rows.Scan(&id, &key, &revision, &action, &at, &raw); err != nil {
			return nil, err
		}
		body, err := DecodeJSON([]byte(raw))
		if err != nil {
			return nil, err
		}
		out = append(out, Object{"id": id, "workspace_id": key, "revision": json.Number(strconv.FormatInt(revision, 10)), "action": action, "at": at, "body": body})
	}
	return out, rows.Err()
}
func (r *Repository) AllEvents(ctx context.Context, key string) ([]Object, error) {
	if _, err := r.Get(ctx, key); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, "SELECT id,workspace_id,revision,action,at,body FROM journal WHERE workspace_id=? ORDER BY revision DESC", key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return repoReadEvents(rows)
}
