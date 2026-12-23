package server

import (
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"sqlcontest/internal/export"
)

// handleLeaderboardExport gives staff the leaderboard as a file. The texts are
// in Russian: a document, unlike the interface, is not translated by the client.
func (s *Server) handleLeaderboardExport(w http.ResponseWriter, r *http.Request, _ *User) {
	id := pathID(r, "id")
	format := r.URL.Query().Get("format")
	types := map[string]string{
		"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"pdf":  "application/pdf",
	}
	if types[format] == "" {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	ctx := r.Context()
	var title, kind string
	var starts, ends time.Time
	var variantsEnabled bool
	if err := s.db.QueryRow(ctx, "SELECT title, kind, starts_at, ends_at, variants_enabled FROM contests WHERE id = $1", id).
		Scan(&title, &kind, &starts, &ends, &variantsEnabled); err != nil {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	tasks, list, err := s.buildLeaderboard(ctx, id)
	if err != nil {
		internal(w, r, err)
		return
	}
	// Times are printed in the time zone of the browser that asked for the file.
	loc, err := time.LoadLocation(r.URL.Query().Get("tz"))
	if err != nil || r.URL.Query().Get("tz") == "" {
		loc = time.Local
	}
	const layout = "02.01.2006 15:04"
	now := time.Now().In(loc)

	heading := "Турнирная таблица"
	if kind == KindExam {
		heading = "Результаты контрольной работы"
	}
	t := export.Table{
		Title: heading + ": " + title,
		Subtitle: []string{
			fmt.Sprintf("Время проведения: %s — %s", starts.In(loc).Format(layout), ends.In(loc).Format(layout)),
			fmt.Sprintf("Участников: %d. Сформировано: %s", len(list), now.Format(layout)),
		},
		Columns: []export.Column{
			{Title: "Место", Align: export.Right},
			{Title: "Участник", Wide: true},
			{Title: "Группа", Wide: true},
			{Title: "Курс", Align: export.Center},
		},
		Notes: []string{
			"«?» — ответ ожидает проверки жюри; «*» — балл выставлен жюри вручную; «—» — решение не отправлялось.",
			"При равенстве баллов выше тот, кто набрал их раньше.",
		},
	}
	max := 0
	if variantsEnabled {
		t.Columns = append(t.Columns,
			export.Column{Title: "Вариант", Wide: true},
			export.Column{Title: "Итого", Align: export.Right})
		t.Notes = append([]string{"Участники разных вариантов получают разные наборы заданий."}, t.Notes...)
	} else {
		for _, task := range tasks {
			max += task.Points
			t.Columns = append(t.Columns, export.Column{Title: "№" + strconv.Itoa(task.Position), Sub: strconv.Itoa(task.Points), Align: export.Center})
		}
		t.Columns = append(t.Columns, export.Column{Title: "Итого", Sub: strconv.Itoa(max), Align: export.Right})
	}
	for _, row := range list {
		cells := []export.Cell{export.Int(row.Place), export.Text(row.Name), export.Text(row.Group), export.Text("")}
		if row.Course != nil {
			cells[3] = export.Int(*row.Course)
		}
		if variantsEnabled {
			t.Rows = append(t.Rows, append(cells, export.Text(row.Variant), export.Int(row.Total)))
			continue
		}
		for _, task := range tasks {
			cell, ok := row.Cells[itoa(task.ID)]
			switch {
			case !ok:
				cells = append(cells, export.Text("—"))
			case cell.Pending:
				cells = append(cells, export.Text("?"))
			case cell.Manual:
				cells = append(cells, export.Text(strconv.Itoa(cell.Score)+"*"))
			default:
				cells = append(cells, export.Int(cell.Score))
			}
		}
		t.Rows = append(t.Rows, append(cells, export.Int(row.Total)))
	}

	var body []byte
	switch format {
	case "xlsx":
		body, err = t.XLSX()
	case "docx":
		body, err = t.DOCX()
	default:
		body, err = t.PDF()
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	name := fmt.Sprintf("%s — %s — %s.%s", heading, title, now.Format("2006-01-02 15-04"), format)
	w.Header().Set("Content-Type", types[format])
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "leaderboard." + format})+"; filename*=UTF-8''"+url.PathEscape(name))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}
