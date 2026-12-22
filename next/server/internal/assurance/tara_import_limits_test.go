package assurance

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// rawWorkbook is a minimal XLSX with one sheet "S" holding sheetData as written.
func rawWorkbook(t *testing.T, sheetData string) Object {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	put := func(name, body string) {
		w, err := z.Create(name)
		if err == nil {
			_, err = w.Write([]byte(body))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	put("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`)
	put("_rels/.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`)
	put("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="S" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	put("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)
	put("xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`+sheetData+`</sheetData></worksheet>`)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return Object{"filename": "t.xlsx", "content_base64": base64.StdEncoding.EncodeToString(buf.Bytes())}
}

func repeatRows(n int, row func(r int) string) string {
	var b strings.Builder
	for r := 1; r <= n; r++ {
		fmt.Fprintf(&b, `<row r="%d">%s</row>`, r, row(r))
	}
	return b.String()
}

// Kilobytes of XML that name far-away cells used to make the server allocate hundreds of MB
// (a value in column XFD) or run out of memory and exit (an empty, styled cell in column XFD).
func TestTaraImportRefusesFarAwayCellsBeforeLoadingTheSheet(t *testing.T) {
	for name, cell := range map[string]string{
		"value":       `<c r="XFD%d"><v>1</v></c>`,
		"styled only": `<c r="A%[1]d" t="inlineStr"><is><t>x</t></is></c><c r="XFD%[1]d" s="1"/>`,
	} {
		payload := rawWorkbook(t, repeatRows(1000, func(r int) string { return fmt.Sprintf(cell, r) }))
		_, err := ResolveTaraImport(payload, DefaultTaraImportLimits())
		if err == nil || !strings.Contains(err.Error(), "单元格区域过大") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestTaraImportStillAppliesItsRowAndColumnLimits(t *testing.T) {
	wide := rawWorkbook(t, `<row r="1"><c r="CW1" t="inlineStr"><is><t>101st column</t></is></c></row>`)
	if _, err := ResolveTaraImport(wide, DefaultTaraImportLimits()); err == nil || err.Error() != "表页列数超出限制" {
		t.Fatalf("column 101: %v", err)
	}
	long := rawWorkbook(t, `<row r="1"><c r="A1" t="inlineStr"><is><t>x</t></is></c></row><row r="5001"><c r="A5001" t="inlineStr"><is><t>row 5001</t></is></c></row>`)
	if _, err := ResolveTaraImport(long, DefaultTaraImportLimits()); err == nil || err.Error() != "表页行数超出限制" {
		t.Fatalf("row 5001: %v", err)
	}
	// A formatted but empty row beyond the limit is not data.
	styled := rawWorkbook(t, `<row r="1"><c r="A1" t="inlineStr"><is><t>x</t></is></c></row><row r="9000"><c r="A9000" s="1"/></row>`)
	if _, err := ResolveTaraImport(styled, DefaultTaraImportLimits()); err == nil || !strings.Contains(err.Error(), "缺少表页或表头") {
		t.Fatalf("styled empty row 9000 should pass the limits and stop at the contract: %v", err)
	}
	big := strings.Repeat("长", DefaultTaraImportLimits().CellBytes/3+1)
	cell := rawWorkbook(t, `<row r="1"><c r="A1" t="inlineStr"><is><t>`+big+`</t></is></c></row>`)
	if _, err := ResolveTaraImport(cell, DefaultTaraImportLimits()); err == nil || err.Error() != "单元格内容过长" {
		t.Fatalf("long cell: %v", err)
	}
}

func TestTaraSheetRowsKeepsGapsAndDropsTrailingBlanks(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	for cell, v := range map[string]string{"A1": "a", "C1": "c", "B4": "b"} {
		if err := book.SetCellValue("Sheet1", cell, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := book.SetCellStyle("Sheet1", "A9", "H9", 0); err != nil {
		t.Fatal(err)
	}
	rows, err := taraSheetRows(book, "Sheet1", DefaultTaraImportLimits())
	if err != nil {
		t.Fatal(err)
	}
	want, _ := book.GetRows("Sheet1")
	if fmt.Sprint(rows) != fmt.Sprint(want) || len(rows) != 4 || rows[3][1] != "b" {
		t.Fatalf("got %q, excelize GetRows gives %q", rows, want)
	}
}

// Projects that build on this change the limits on the Repository and the server; nothing else
// holds a copy.
func TestTaraImportUsesTheLimitsConfiguredOnTheRepositoryAndServer(t *testing.T) {
	twoRows := rawWorkbook(t, `<row r="1"><c r="A1" t="inlineStr"><is><t>a</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>b</t></is></c></row>`)
	limits := DefaultTaraImportLimits()
	limits.Rows = 1
	if _, err := ResolveTaraImport(twoRows, limits); err == nil || err.Error() != "表页行数超出限制" {
		t.Fatalf("rows: %v", err)
	}
	limits = DefaultTaraImportLimits()
	limits.LoadCells = 3
	if _, err := ResolveTaraImport(twoRows, limits); err == nil || !strings.Contains(err.Error(), "上限 3 个") {
		t.Fatalf("load cells: %v", err)
	}

	h, repo, _ := httpTestServer(t)
	path := "/api/v1/workspaces/" + httpCreate(t, h)
	payload, _ := json.Marshal(twoRows)
	repo.TaraImport.FileBytes = 100
	for _, route := range []string{"/tara-import-previews", "/tara-imports"} {
		got := httpCall(h, "POST", path+route, string(payload), map[string]string{"If-Match": `"0"`, "Idempotency-Key": "limit" + strings.ReplaceAll(route, "/", "-")})
		if got.Code != 422 || !strings.Contains(got.Body.String(), "超过 0.0001 MB 导入限制") {
			t.Fatalf("%s: %d %s", route, got.Code, got.Body.String())
		}
	}
	h.(*HTTPServer).MaxBodyBytes = 100
	got := httpCall(h, "POST", path+"/tara-import-previews", string(payload), nil)
	if got.Code != 413 || !strings.Contains(got.Body.String(), "单次保存限制为 0.0001 MB") {
		t.Fatalf("body limit: %d %s", got.Code, got.Body.String())
	}
}
