package assurance

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
)

// An imported workbook's bytes, the file and the pictures in it, never change, while every
// change to a project rewrites its workspace. So they are kept here, under the import's id
// (derived from the file's SHA-256, which the workspace keeps), and the workspace keeps only what
// describes them. Checkpoints and sealed baselines made before this split still hold the bytes
// inline: their hashes cover them.
const taraSourceSchema = `
 CREATE TABLE IF NOT EXISTS tara_sources (id TEXT PRIMARY KEY, original BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS tara_source_images (source_id TEXT NOT NULL, n INTEGER NOT NULL, data BLOB NOT NULL,
 PRIMARY KEY(source_id,n));`

// detachTaraSource stores the bytes ws's import carries inline, as ResolveTaraImport reads them
// and as workspaces held them before this split, and removes them from ws.
func detachTaraSource(ctx context.Context, tx *sql.Tx, ws Object) error {
	source := dObj(ws["tara_import"])
	original, inline := source["original_base64"].(string)
	if !inline {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(original)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO tara_sources(id,original) VALUES(?,?)", source["id"], data); err != nil {
		return err
	}
	for n, raw := range dList(source["images"]) {
		image := dObj(raw)
		if data, err = base64.StdEncoding.DecodeString(dStr(image["content_base64"])); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO tara_source_images(source_id,n,data) VALUES(?,?,?)", source["id"], n, data); err != nil {
			return err
		}
		delete(image, "content_base64")
	}
	delete(source, "original_base64")
	return nil
}

// detachStoredTaraSources is upgrade 1: it detaches the bytes of workspaces saved before the split.
func detachStoredTaraSources(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM workspaces WHERE json_extract(body,'$.tara_import.original_base64') IS NOT NULL")
	if err != nil {
		return err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		ws, err := readObject(tx.QueryRowContext(ctx, "SELECT body FROM workspaces WHERE id=?", id))
		if err != nil {
			return err
		}
		if err = detachTaraSource(ctx, tx, ws); err != nil {
			return err
		}
		body, err := repoBody(ws)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE workspaces SET body=? WHERE id=?", body, id); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) taraSourceFile(ctx context.Context, id string) ([]byte, error) {
	return r.taraSourceBytes(ctx, "SELECT original FROM tara_sources WHERE id=?", id)
}
func (r *Repository) taraSourceImage(ctx context.Context, id string, n int) ([]byte, error) {
	return r.taraSourceBytes(ctx, "SELECT data FROM tara_source_images WHERE source_id=? AND n=?", id, n)
}
func (r *Repository) taraSourceBytes(ctx context.Context, query string, args ...any) ([]byte, error) {
	var data []byte
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return data, err
}
