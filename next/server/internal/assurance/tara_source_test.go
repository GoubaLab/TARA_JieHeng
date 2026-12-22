package assurance

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// taraFixtureWithPicture is the synthetic workbook with a PNG on its first sheet.
func taraFixtureWithPicture(t *testing.T) (workbook, picture []byte) {
	t.Helper()
	f, e := excelize.OpenReader(bytes.NewReader(taraFixture(t)))
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	var pic bytes.Buffer
	if e = png.Encode(&pic, image.NewGray(image.Rect(0, 0, 8, 8))); e != nil {
		t.Fatal(e)
	}
	if e = f.AddPictureFromBytes(f.GetSheetList()[0], "Z2", &excelize.Picture{Extension: ".png", File: pic.Bytes()}); e != nil {
		t.Fatal(e)
	}
	b, e := f.WriteToBuffer()
	if e != nil {
		t.Fatal(e)
	}
	return b.Bytes(), pic.Bytes()
}

// An imported workbook's bytes are stored once, outside the workspace every change rewrites,
// and are served from there.
func TestTaraSourceBytesAreServedFromOutsideTheWorkspace(t *testing.T) {
	h, repo, _ := httpTestServer(t)
	id := httpCreate(t, h)
	path := "/api/v1/workspaces/" + id
	workbook, picture := taraFixtureWithPicture(t)
	payload, _ := json.Marshal(taraPayload(workbook))
	created := httpCall(h, "POST", path+"/tara-imports", string(payload), map[string]string{"If-Match": `"0"`, "Idempotency-Key": "tara-source-test-01"})
	if created.Code != 201 {
		t.Fatal(created.Code, created.Body.String())
	}
	var body string
	if e := repo.db.QueryRow("SELECT body FROM workspaces WHERE id=?", id).Scan(&body); e != nil || strings.Contains(body, "base64") {
		t.Fatal("workbook bytes stored in the workspace", e)
	}
	ws, _ := repo.Get(context.Background(), id)
	source := dObj(ws["tara_import"])
	if images := dList(source["images"]); len(images) != 1 || dObj(images[0])["mime"] != "image/png" {
		t.Fatal("picture description", images)
	}
	base := path + "/tara-imports/" + dStr(source["id"])
	if got := httpCall(h, "GET", base+"/source", "", nil); got.Code != 200 || !bytes.Equal(got.Body.Bytes(), workbook) {
		t.Fatal("workbook download", got.Code)
	}
	if got := httpCall(h, "GET", base+"/images/0", "", nil); got.Code != 200 || got.Header().Get("Content-Type") != "image/png" || !bytes.Equal(got.Body.Bytes(), picture) {
		t.Fatal("picture", got.Code, got.Header())
	}
	for _, missing := range []string{base + "/images/1", base + "/images/-1", base + "/images/x", path + "/tara-imports/wrong/images/0"} {
		if got := httpCall(h, "GET", missing, "", nil); got.Code != 404 {
			t.Fatal(missing, got.Code)
		}
	}
}

// Databases written before the split hold workbooks inline, in workspaces and in checkpoints.
// Opening one moves the workspaces' bytes out once. Checkpoints keep theirs, which their hash
// covers, and restoring one moves its bytes out as it is restored.
func TestUpgradeAndRestoreMoveInlineWorkbooksOutOfWorkspaces(t *testing.T) {
	ctx := context.Background()
	repo, path := repositoryTest(t)
	workbook, picture := taraFixtureWithPicture(t)
	inline, _, e := Apply(repoTestCreate(t, repo), "import-tara", taraImport(t, workbook))
	if e != nil {
		t.Fatal(e)
	}
	id := dStr(inline["id"])
	body, _ := repoBody(inline)
	tx, _ := repo.db.BeginTx(ctx, nil)
	_, e = tx.ExecContext(ctx, "UPDATE workspaces SET body=? WHERE id=?", body, id)
	if e != nil {
		t.Fatal(e)
	}
	checkpoint, e := checkpointInTx(ctx, tx, inline, "拆分前的还原点", "test")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.ExecContext(ctx, "PRAGMA user_version=0"); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	repo.Close()

	repo, e = NewRepository(path)
	if e != nil {
		t.Fatal(e)
	}
	defer repo.Close()
	var version int
	repo.db.QueryRow("PRAGMA user_version").Scan(&version)
	stored, _ := repo.Get(ctx, id)
	sourceID := dStr(dObj(stored["tara_import"])["id"])
	if body, _ = repoBody(stored); version != len(Upgrades) || strings.Contains(body, "base64") {
		t.Fatal("upgrade left the workbook inline", version)
	}
	if got, e := repo.taraSourceFile(ctx, sourceID); e != nil || !bytes.Equal(got, workbook) {
		t.Fatal("upgraded workbook", e)
	}
	if got, e := repo.taraSourceImage(ctx, sourceID, 0); e != nil || !bytes.Equal(got, picture) {
		t.Fatal("upgraded picture", e)
	}
	var raw string
	if repo.db.QueryRow("SELECT body FROM workspace_checkpoints WHERE id=?", checkpoint["id"]).Scan(&raw); !strings.Contains(raw, "original_base64") {
		t.Fatal("upgrade rewrote a checkpoint")
	}

	if _, e = repo.db.Exec("DELETE FROM tara_sources; DELETE FROM tara_source_images"); e != nil {
		t.Fatal(e)
	}
	if _, _, e = repo.restoreCheckpoint(ctx, id, dStr(checkpoint["id"]), "restore-inline-checkpoint", "验证拆分前的还原点", "test", int64(dInt(stored["revision"]))); e != nil {
		t.Fatal(e)
	}
	restored, _ := repo.Get(ctx, id)
	if body, _ = repoBody(restored); strings.Contains(body, "base64") {
		t.Fatal("restore put the workbook back inline")
	}
	if got, e := repo.taraSourceFile(ctx, sourceID); e != nil || !bytes.Equal(got, workbook) {
		t.Fatal("restored workbook", e)
	}
	if got, e := repo.taraSourceImage(ctx, sourceID, 0); e != nil || !bytes.Equal(got, picture) {
		t.Fatal("restored picture", e)
	}
}
