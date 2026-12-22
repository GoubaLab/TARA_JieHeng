package assurance

import (
	"net/http"
	"strconv"
)

func (s *HTTPServer) taraPreview(w http.ResponseWriter, r *http.Request) error {
	if _, e := httpQuery(r); e != nil {
		return e
	}
	if _, e := s.repository.Get(r.Context(), r.PathValue("workspace_id")); e != nil {
		return e
	}
	payload, e := s.readPayload(w, r)
	if e != nil {
		return e
	}
	ws, e := ResolveTaraImport(payload, s.repository.TaraImport)
	if e != nil {
		return e
	}
	result := taraSummary(ws)
	result["title"], result["method"] = ws["title"], ws["method"]
	return writeJSON(w, r, 200, result)
}
func (s *HTTPServer) taraSource(w http.ResponseWriter, r *http.Request) error {
	if _, e := httpQuery(r); e != nil {
		return e
	}
	ws, e := s.repository.Get(r.Context(), r.PathValue("workspace_id"))
	if e != nil {
		return e
	}
	source := dObj(ws["tara_import"])
	if source["id"] != r.PathValue("resource_id") {
		return ErrNotFound
	}
	data, e := s.repository.taraSourceFile(r.Context(), dStr(source["id"]))
	if e != nil {
		return e
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="tara-source.xlsx"`)
	w.WriteHeader(200)
	_, e = w.Write(data)
	return e
}

// taraImage serves picture n of the workspace's imported workbook, as tara_import.images lists them.
func (s *HTTPServer) taraImage(w http.ResponseWriter, r *http.Request) error {
	if _, e := httpQuery(r); e != nil {
		return e
	}
	ws, e := s.repository.Get(r.Context(), r.PathValue("workspace_id"))
	if e != nil {
		return e
	}
	source := dObj(ws["tara_import"])
	images := dList(source["images"])
	n, e := strconv.Atoi(r.PathValue("n"))
	if source["id"] != r.PathValue("resource_id") || e != nil || n < 0 || n >= len(images) {
		return ErrNotFound
	}
	data, e := s.repository.taraSourceImage(r.Context(), dStr(source["id"]), n)
	if e != nil {
		return e
	}
	w.Header().Set("Content-Type", dStr(dObj(images[n])["mime"]))
	w.WriteHeader(200)
	_, e = w.Write(data)
	return e
}
func (s *HTTPServer) taraImportResource(w http.ResponseWriter, r *http.Request) error {
	if _, e := httpQuery(r); e != nil {
		return e
	}
	ws, e := s.repository.Get(r.Context(), r.PathValue("workspace_id"))
	if e != nil {
		return e
	}
	source := dObj(ws["tara_import"])
	if source["id"] != r.PathValue("resource_id") {
		return ErrNotFound
	}
	result := Clone(source)
	delete(result, "original_base64")
	setETag(w, ws)
	return writeJSON(w, r, 200, result)
}
