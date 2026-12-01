package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"
)

const (
	customTestPrefix = "custom-"
	maxCustomQuestions = 100
	maxCustomChoices = 10
	maxCSVChoices = 8
)

type testOption struct {
	ID string `json:"id"`
	Title string `json:"title"`
	Questions int `json:"questions"`
	Custom bool `json:"custom"`
}

func (a *app) testOptions(ctx context.Context) ([]testOption, error) {
	tests := make([]testOption, 0, len(a.catalog))
	for _, t := range a.catalog {
		tests = append(tests, testOption{ID: t.ID, Title: t.Title, Questions: len(t.Questions)})
	}
	rows, err := a.db.QueryContext(ctx, `SELECT id, title, jsonb_array_length(questions)
		FROM quiz_custom_tests WHERE removed_at IS NULL ORDER BY lower(title), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var entry testOption
		if err := rows.Scan(&id, &entry.Title, &entry.Questions); err != nil {
			return nil, err
		}
		entry.ID = customTestPrefix + strconv.FormatInt(id, 10)
		entry.Custom = true
		tests = append(tests, entry)
	}
	return tests, rows.Err()
}

func (a *app) assignableTest(ctx context.Context, id string) (test, error) {
	return a.loadTest(ctx, a.db, id)
}

func (a *app) loadTest(ctx context.Context, db directionWriter, id string) (test, error) {
	if id == "" {
		id = generalTest
	}
	for _, entry := range a.catalog {
		if entry.ID == id {
			return entry, nil
		}
	}
	key, err := customTestKey(id)
	if err != nil {
		return test{}, err
	}
	entry := test{ID: id}
	var bank []byte
	err = db.QueryRowContext(ctx, "SELECT title, questions, removed_at IS NOT NULL FROM quiz_custom_tests WHERE id=$1 FOR SHARE", key).
		Scan(&entry.Title, &bank, &entry.removed)
	if errors.Is(err, sql.ErrNoRows) {
		return test{}, problem{404, "Тест не найден"}
	}
	if err != nil {
		return test{}, err
	}
	return entry, json.Unmarshal(bank, &entry.Questions)
}

type customTestInput struct {
	Title string `json:"title"`
	Questions []customQuestionInput `json:"questions"`
}
type customQuestionInput struct {
	Text string `json:"text"`
	Choices []string `json:"choices"`
	Correct *int `json:"correct"`
	CorrectMany []int `json:"-"`
}

func (a *app) createTest(w http.ResponseWriter, r *http.Request) error {
	var input customTestInput
	if err := readJSONLimit(w, r, &input, 2<<20); err != nil {
		return err
	}
	return a.saveTest(w, r, input)
}

func (a *app) saveTest(w http.ResponseWriter, r *http.Request, input customTestInput) error {
	title := normalize(input.Title)
	if !validLength(title, 120) {
		return problem{400, "Введите название теста длиной до 120 символов"}
	}
	if len(input.Questions) < 1 || len(input.Questions) > maxCustomQuestions {
		return problem{400, "Добавьте от 1 до 100 вопросов"}
	}
	bank := make([]question, 0, len(input.Questions))
	for i, item := range input.Questions {
		text := strings.TrimSpace(item.Text)
		correct := item.CorrectMany
		if item.Correct != nil {
			correct = []int{*item.Correct}
		}
		if !validLength(text, 1000) || len(item.Choices) < 2 || len(item.Choices) > maxCustomChoices || len(correct) == 0 {
			return problem{400, fmt.Sprintf("Вопрос %d: заполните текст, добавьте 2–10 вариантов и отметьте правильные", i+1)}
		}
		for _, index := range correct {
			if index < 0 || index >= len(item.Choices) {
				return problem{400, fmt.Sprintf("Вопрос %d: правильный ответ отсутствует среди вариантов", i+1)}
			}
		}
		for j, choice := range item.Choices {
			item.Choices[j] = strings.TrimSpace(choice)
			if !validLength(item.Choices[j], 400) {
				return problem{400, fmt.Sprintf("Вопрос %d: заполните вариант %d длиной до 400 символов", i+1, j+1)}
			}
		}
		q := question{Text: text, Choices: item.Choices, Correct: correct[0]}
		if len(correct) > 1 {
			q.CorrectMany = correct
		}
		bank = append(bank, q)
	}
	encoded, err := json.Marshal(bank)
	if err != nil {
		return err
	}
	var id int64
	// Identical submissions return the same test, including a retry after a lost response.
	err = a.db.QueryRowContext(r.Context(), `INSERT INTO quiz_custom_tests(title, questions) VALUES ($1, $2)
		ON CONFLICT (lower(title)) WHERE removed_at IS NULL DO UPDATE SET title=quiz_custom_tests.title
		WHERE quiz_custom_tests.questions=EXCLUDED.questions
		RETURNING id, title`, title, string(encoded)).Scan(&id, &title)
	if errors.Is(err, sql.ErrNoRows) {
		return problem{409, "Тест с таким названием уже существует. Укажите другое название."}
	}
	if err != nil {
		return err
	}
	writeJSON(w, 201, testOption{ID: customTestPrefix + strconv.FormatInt(id, 10), Title: title, Questions: len(bank), Custom: true})
	return nil
}

func customTestKey(id string) (int64, error) {
	number, prefixed := strings.CutPrefix(id, customTestPrefix)
	key, err := strconv.ParseInt(number, 10, 64)
	if !prefixed || err != nil || key < 1 || strconv.FormatInt(key, 10) != number {
		return 0, problem{400, "Выберите свой тест из списка"}
	}
	return key, nil
}

func (a *app) renameTest(w http.ResponseWriter, r *http.Request) error {
	key, err := customTestKey(r.PathValue("id"))
	if err != nil {
		return err
	}
	var input struct{ Title string `json:"title"` }
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	title := normalize(input.Title)
	if !validLength(title, 120) {
		return problem{400, "Введите название теста длиной до 120 символов"}
	}
	var questions int
	err = a.db.QueryRowContext(r.Context(), `UPDATE quiz_custom_tests SET title=$2
		WHERE id=$1 AND removed_at IS NULL RETURNING jsonb_array_length(questions)`, key, title).Scan(&questions)
	var duplicate *pq.Error
	if errors.As(err, &duplicate) && duplicate.Code == "23505" {
		return problem{409, "Тест с таким названием уже существует. Укажите другое название."}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return problem{404, "Тест не найден"}
	}
	if err != nil {
		return err
	}
	writeJSON(w, 200, testOption{ID: r.PathValue("id"), Title: title, Questions: questions, Custom: true})
	return nil
}

func (a *app) removeTest(w http.ResponseWriter, r *http.Request) error {
	key, err := customTestKey(r.PathValue("id"))
	if err != nil {
		return err
	}
	if _, err := a.db.ExecContext(r.Context(), `UPDATE quiz_custom_tests SET removed_at=clock_timestamp()
		WHERE id=$1 AND removed_at IS NULL`, key); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var testCSVHeader = []string{
	"Название теста", "Вопрос", "Вариант 1", "Вариант 2", "Вариант 3", "Вариант 4",
	"Вариант 5", "Вариант 6", "Вариант 7", "Вариант 8", "Правильный вариант",
}

func (a *app) testTemplate(w http.ResponseWriter, r *http.Request) error {
	if r.URL.Query().Get("format") == "csv" {
		return downloadTestCSV(w, "OPP-test-template.csv", test{})
	}
	return downloadTestXLSX(w, "OPP-test-template.xlsx", test{})
}

func (a *app) exportTest(w http.ResponseWriter, r *http.Request) error {
	entry, err := a.assignableTest(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if entry.removed {
		return problem{404, "Тест удалён"}
	}
	if r.URL.Query().Get("format") == "csv" {
		return downloadTestCSV(w, "OPP-test.csv", entry)
	}
	return downloadTestXLSX(w, "OPP-test.xlsx", entry)
}

func downloadTestCSV(w http.ResponseWriter, filename string, entry test) error {
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF")
	out := csv.NewWriter(&buf)
	out.Comma, out.UseCRLF = ';', true
	if err := out.Write(testCSVHeader); err != nil {
		return err
	}
	for _, question := range entry.Questions {
		if len(question.Choices) > maxCSVChoices || len(question.CorrectMany) > 1 {
			return problem{400, "Для этого теста используйте экспорт в Excel"}
		}
		row := make([]string, len(testCSVHeader))
		row[0], row[1] = entry.Title, question.Text
		copy(row[2:2+maxCSVChoices], question.Choices)
		row[len(row)-1] = strconv.Itoa(question.Correct + 1)
		for i, value := range row {
			if spreadsheetPrefix(value) {
				row[i] = "'" + value
			}
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	if err := out.Error(); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	_, err := w.Write(buf.Bytes())
	return err
}

func spreadsheetPrefix(value string) bool {
	value = strings.TrimLeft(value, " \t\r\n")
	return value != "" && strings.ContainsRune("=+-@'", rune(value[0]))
}

func (a *app) importTest(w http.ResponseWriter, r *http.Request) error {
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType == testXLSXType {
		return a.importTestXLSX(w, r)
	}
	if contentType != "text/csv" {
		return problem{415, "Ожидается CSV-файл"}
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		return problem{400, "Не удалось прочитать CSV-файл (максимум 2 МБ)"}
	}
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	if !utf8.Valid(data) {
		return problem{400, "Сохраните файл в формате CSV UTF-8"}
	}
	in := csv.NewReader(bytes.NewReader(data))
	in.Comma = ';'
	in.FieldsPerRecord = len(testCSVHeader)
	header, err := in.Read()
	if err != nil {
		in = csv.NewReader(bytes.NewReader(data))
		in.FieldsPerRecord = len(testCSVHeader)
		header, err = in.Read()
	}
	if err != nil {
		return problem{400, "Не удалось прочитать заголовки. Используйте скачанный шаблон CSV"}
	}
	for i, label := range header {
		if strings.TrimSpace(label) != testCSVHeader[i] {
			return problem{400, "Порядок и названия столбцов должны совпадать с шаблоном CSV"}
		}
	}
	var input customTestInput
	for line := 2; ; line++ {
		row, err := in.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return problem{400, fmt.Sprintf("Строка %d: проверьте формат CSV", line)}
		}
		empty := true
		for i, value := range row {
			if strings.HasPrefix(value, "'") && spreadsheetPrefix(value[1:]) {
				row[i] = value[1:]
			}
			empty = empty && strings.TrimSpace(row[i]) == ""
		}
		if empty {
			continue
		}
		title := normalize(row[0])
		if input.Title == "" {
			input.Title = title
		}
		if title != "" && title != input.Title {
			return problem{400, fmt.Sprintf("Строка %d: один файл должен содержать один тест", line)}
		}
		choices := row[2:2+maxCSVChoices]
		for len(choices) > 0 && strings.TrimSpace(choices[len(choices)-1]) == "" {
			choices = choices[:len(choices)-1]
		}
		correct, err := strconv.Atoi(strings.TrimSpace(row[len(row)-1]))
		if err != nil || correct < 1 || correct > len(choices) {
			return problem{400, fmt.Sprintf("Строка %d: укажите номер правильного варианта", line)}
		}
		correct--
		input.Questions = append(input.Questions, customQuestionInput{Text: row[1], Choices: choices, Correct: &correct})
		if len(input.Questions) > maxCustomQuestions {
			return problem{400, "В одном тесте может быть не более 100 вопросов"}
		}
	}
	return a.saveTest(w, r, input)
}
