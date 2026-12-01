package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
)

const testXLSXType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
const maxWorksheetBytes = 8 << 20

func downloadTestXLSX(w http.ResponseWriter, filename string, entry test) error {
	header := make([]any, 2+maxCustomChoices)
	header[0], header[1], header[2] = "Вопрос", "Правильный ответ", "Ответы:"
	widths := []int{55, 33}
	for range maxCustomChoices {
		widths = append(widths, 24)
	}
	sheet := sheetData{name: "Тест", rows: [][]any{header}, widths: widths, textColumns: true}
	for _, q := range entry.Questions {
		row := []any{q.Text, formatCorrectAnswers(q)}
		for _, option := range q.Choices {
			row = append(row, option)
		}
		sheet.rows = append(sheet.rows, row)
	}
	data, err := workbook([]sheetData{sheet})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", testXLSXType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	_, err = w.Write(data)
	return err
}

func formatCorrectAnswers(q question) string {
	if len(q.CorrectMany) < 2 {
		return q.Choices[q.Correct]
	}
	var buf strings.Builder
	writer := csv.NewWriter(&buf)
	answers := make([]string, 0, len(q.CorrectMany))
	for _, index := range q.CorrectMany {
		answers = append(answers, q.Choices[index])
	}
	_ = writer.Write(answers)
	writer.Flush()
	return strings.TrimSuffix(buf.String(), "\n")
}

func (a *app) importTestXLSX(w http.ResponseWriter, r *http.Request) error {
	title := normalize(r.URL.Query().Get("title"))
	if !validLength(title, 120) {
		return problem{400, "Введите название теста перед загрузкой Excel"}
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		return problem{400, "Не удалось прочитать Excel-файл (максимум 2 МБ)"}
	}
	rows, err := readTestWorksheet(data)
	if err != nil {
		return problem{400, "Не удалось прочитать Excel-файл. Используйте шаблон .xlsx"}
	}
	if len(rows) == 0 || !strings.EqualFold(rows[0].cells[0], "Вопрос") ||
		!strings.EqualFold(rows[0].cells[1], "Правильный ответ") {
		return problem{400, "В первых двух столбцах должны быть заголовки «Вопрос» и «Правильный ответ»"}
	}
	input := customTestInput{Title: title}
	for _, row := range rows[1:] {
		text, answer := row.cells[0], row.cells[1]
		var choices []string
		for _, value := range row.cells[2:] {
			if value != "" && !slices.Contains(choices, value) {
				choices = append(choices, value)
			}
		}
		if text == "" && answer == "" && len(choices) == 0 {
			continue
		}
		correct, ok := worksheetCorrect(answer, choices)
		if !ok {
			return problem{400, fmt.Sprintf("Строка %d: каждый правильный ответ должен совпадать с одним из вариантов", row.number)}
		}
		input.Questions = append(input.Questions, customQuestionInput{Text: text, Choices: choices, CorrectMany: correct})
		if len(input.Questions) > maxCustomQuestions {
			return problem{400, "В одном тесте может быть не более 100 вопросов"}
		}
	}
	return a.saveTest(w, r, input)
}

func worksheetCorrect(answer string, choices []string) ([]int, bool) {
	if i := slices.Index(choices, answer); i >= 0 {
		return []int{i}, true
	}
	reader := csv.NewReader(strings.NewReader(answer))
	reader.TrimLeadingSpace = true
	parts, err := reader.Read()
	if err != nil {
		return nil, false
	}
	if _, err := reader.Read(); err != io.EOF {
		return nil, false
	}
	var correct []int
	for _, part := range parts {
		i := slices.Index(choices, strings.TrimSpace(part))
		if i < 0 {
			return nil, false
		}
		if !slices.Contains(correct, i) {
			correct = append(correct, i)
		}
	}
	slices.Sort(correct)
	return correct, len(correct) > 0
}

type worksheetRow struct {
	number int
	cells  [2 + maxCustomChoices]string
}

type excelString struct {
	Text string   // Direct text for a plain cell.
	Runs []string // Formatted text runs, in document order.
}

func (s excelString) value() string {
	return s.Text + strings.Join(s.Runs, "")
}

func readTestWorksheet(data []byte) ([]worksheetRow, error) {
	book, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Sheets []struct {
			ID string `xml:"id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := decodeTestXML(book, "xl/workbook.xml", &manifest); err != nil {
		return nil, err
	}
	if len(manifest.Sheets) == 0 {
		return nil, fmt.Errorf("no worksheets")
	}
	var rels struct {
		Items []struct {
			ID     string `xml:"Id,attr"`
			Type   string `xml:"Type,attr"`
			Target string `xml:"Target,attr"`
			Mode   string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}
	if err := decodeTestXML(book, "xl/_rels/workbook.xml.rels", &rels); err != nil {
		return nil, err
	}
	var sheetPath, sharedPath string
	for _, rel := range rels.Items {
		if rel.Mode == "External" {
			continue
		}
		target := path.Join("xl", rel.Target)
		if strings.HasPrefix(rel.Target, "/") {
			target = path.Clean(strings.TrimPrefix(rel.Target, "/"))
		}
		if rel.ID == manifest.Sheets[0].ID && strings.HasSuffix(rel.Type, "/worksheet") {
			sheetPath = target
		}
		if strings.HasSuffix(rel.Type, "/sharedStrings") {
			sharedPath = target
		}
	}
	if sheetPath == "" {
		return nil, fmt.Errorf("worksheet path missing")
	}
	type stringCell struct {
		Text string   `xml:"t"`
		Runs []string `xml:"r>t"`
	}
	var shared struct {
		Items []stringCell `xml:"si"`
	}
	if sharedPath != "" {
		if err := decodeTestXML(book, sharedPath, &shared); err != nil {
			return nil, err
		}
	}
	var sheet struct {
		Rows []struct {
			Number int `xml:"r,attr"`
			Cells []struct {
				Ref string `xml:"r,attr"`
				Type string `xml:"t,attr"`
				Value string `xml:"v"`
				Inline stringCell `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := decodeTestXML(book, sheetPath, &sheet); err != nil {
		return nil, err
	}
	var out []worksheetRow
	for _, source := range sheet.Rows {
		row := worksheetRow{number: source.Number}
		if row.number == 0 {
			row.number = len(out) + 1
		}
		index := 0
		for _, cell := range source.Cells {
			if cell.Ref != "" {
				index = 0
				for _, c := range cell.Ref {
					if c < 'A' || c > 'Z' {
						break
					}
					index = index*26 + int(c-'A'+1)
					if index > len(row.cells) {
						break
					}
				}
				index--
			}
			if index < 0 {
				return nil, fmt.Errorf("invalid cell reference")
			}
			value := cell.Value
			switch cell.Type {
			case "inlineStr":
				value = excelString(cell.Inline).value()
			case "s":
				key, err := strconv.Atoi(value)
				if err != nil || key < 0 || key >= len(shared.Items) {
					return nil, fmt.Errorf("invalid shared string")
				}
				value = excelString(shared.Items[key]).value()
			}
			if index < len(row.cells) {
				row.cells[index] = strings.TrimSpace(value)
			} else if strings.TrimSpace(value) != "" {
				return nil, fmt.Errorf("too many worksheet columns")
			}
			index++
		}
		out = append(out, row)
	}
	return out, nil
}

func decodeTestXML(book *zip.Reader, name string, dest any) error {
	for _, file := range book.File {
		if file.Name == name && file.UncompressedSize64 > maxWorksheetBytes {
			return fmt.Errorf("worksheet XML too large")
		}
	}
	reader, err := book.Open(name)
	if err != nil {
		return err
	}
	defer reader.Close()
	return xml.NewDecoder(io.LimitReader(reader, maxWorksheetBytes)).Decode(dest)
}
