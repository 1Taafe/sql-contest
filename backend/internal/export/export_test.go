package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func sample(tasks, rows int) Table {
	t := Table{
		Title:    "Турнирная таблица: Олимпиада <SQL> & \"базы\"",
		Subtitle: []string{"Время проведения: 13.10.2026 10:00 — 13.10.2026 13:00", "Участников: 3"},
		Columns:  []Column{{Title: "Место", Align: Right}, {Title: "Участник", Wide: true}, {Title: "Группа", Wide: true}, {Title: "Курс", Align: Center}},
		Notes:    []string{"«?» — ответ ожидает проверки.", "При равенстве баллов выше тот, кто набрал их раньше."},
	}
	for i := 1; i <= tasks; i++ {
		t.Columns = append(t.Columns, Column{Title: fmt.Sprintf("№%d", i), Sub: "10", Align: Center})
	}
	t.Columns = append(t.Columns, Column{Title: "Итого", Sub: fmt.Sprint(tasks * 10), Align: Right})
	for r := 1; r <= rows; r++ {
		row := []Cell{Int(r), Text(fmt.Sprintf("Константинопольский Александр Владимирович %d", r)), Text("ИСиТ-3"), Int(3)}
		for i := 0; i < tasks; i++ {
			switch (i + r) % 4 {
			case 0:
				row = append(row, Text("—"))
			case 1:
				row = append(row, Text("7*"))
			case 2:
				row = append(row, Text("?"))
			default:
				row = append(row, Int(10))
			}
		}
		t.Rows = append(t.Rows, append(row, Int(100-r)))
	}
	return t
}

// Every part of an office file must be well-formed XML.
func checkZip(t *testing.T, data []byte) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		rc, _ := f.Open()
		dec := xml.NewDecoder(rc)
		for {
			if _, err := dec.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", f.Name, err)
			}
		}
		rc.Close()
	}
}

func TestFormats(t *testing.T) {
	for _, size := range [][2]int{{11, 60}, {25, 3}, {0, 0}} {
		table := sample(size[0], size[1])
		xlsx, err := table.XLSX()
		if err != nil {
			t.Fatal(err)
		}
		checkZip(t, xlsx)
		docx, err := table.DOCX()
		if err != nil {
			t.Fatal(err)
		}
		checkZip(t, docx)
		pdf, err := table.PDF()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
			t.Fatal("not a PDF")
		}
		// EXPORT_OUT keeps the files for a look in the office applications.
		if dir := os.Getenv("EXPORT_OUT"); dir != "" {
			for ext, data := range map[string][]byte{"xlsx": xlsx, "docx": docx, "pdf": pdf} {
				_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("t%d.%s", size[0], ext)), data, 0o644)
			}
		}
	}
}
