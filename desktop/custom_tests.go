package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

const (
	generalTestID = "general"
	customTestPrefix = "custom-"
	maxCustomQuestions = 100
	maxCustomChoices = 8
)

type testOption struct {
	ID string `json:"id"`
	Title string `json:"title"`
	Total int `json:"total"`
	Custom bool `json:"custom"`
}

func (a *app) testOptions(ctx context.Context) ([]testOption, error) {
	tests := make([]testOption, 0, len(a.catalog))
	for _, t := range a.catalog {
		tests = append(tests, testOption{ID: t.ID, Title: t.Title, Total: len(t.Questions)})
	}
	rows, err := a.db.QueryContext(ctx, `SELECT id, title, jsonb_array_length(questions)
		FROM quiz_custom_tests ORDER BY lower(title), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var entry testOption
		if err := rows.Scan(&id, &entry.Title, &entry.Total); err != nil {
			return nil, err
		}
		entry.ID = customTestPrefix + strconv.FormatInt(id, 10)
		entry.Custom = true
		tests = append(tests, entry)
	}
	return tests, rows.Err()
}

func (a *app) assignableTest(ctx context.Context, id string) (test, error) {
	if id == "" || id == generalTestID {
		for _, entry := range a.catalog {
			if entry.ID == generalTestID {
				return entry, nil
			}
		}
		return test{}, errors.New("общий тест отсутствует в банке вопросов")
	}
	number, prefixed := strings.CutPrefix(id, customTestPrefix)
	key, err := strconv.ParseInt(number, 10, 64)
	if !prefixed || err != nil || key < 1 || strconv.FormatInt(key, 10) != number {
		return test{}, problem{400, "Выберите тест из списка"}
	}
	entry := test{ID: id}
	var bank []byte
	err = a.db.QueryRowContext(ctx, "SELECT title, questions FROM quiz_custom_tests WHERE id=$1", key).
		Scan(&entry.Title, &bank)
	if errors.Is(err, sql.ErrNoRows) {
		return test{}, problem{404, "Тест не найден"}
	}
	if err != nil {
		return test{}, err
	}
	return entry, json.Unmarshal(bank, &entry.Questions)
}

func (a *app) createTest(w http.ResponseWriter, r *http.Request) error {
	var input struct {
		Title string `json:"title"`
		Questions []struct {
			Text string `json:"text"`
			Choices []string `json:"choices"`
			Correct *int `json:"correct"`
		} `json:"questions"`
	}
	if err := readJSONLimit(w, r, &input, 2<<20); err != nil {
		return err
	}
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
		if !validLength(text, 1000) || len(item.Choices) < 2 || len(item.Choices) > maxCustomChoices ||
			item.Correct == nil || *item.Correct < 0 || *item.Correct >= len(item.Choices) {
			return problem{400, fmt.Sprintf("Вопрос %d: заполните текст, добавьте 2–8 вариантов и отметьте правильный", i+1)}
		}
		for j, choice := range item.Choices {
			item.Choices[j] = strings.TrimSpace(choice)
			if !validLength(item.Choices[j], 400) {
				return problem{400, fmt.Sprintf("Вопрос %d: заполните вариант %d длиной до 400 символов", i+1, j+1)}
			}
		}
		bank = append(bank, question{Text: text, Choices: item.Choices, Correct: *item.Correct})
	}
	encoded, err := json.Marshal(bank)
	if err != nil {
		return err
	}
	var id int64
	// Identical submissions return the same test, including a retry after a lost response.
	err = a.db.QueryRowContext(r.Context(), `INSERT INTO quiz_custom_tests(title, questions) VALUES ($1, $2)
		ON CONFLICT (lower(title)) DO UPDATE SET title=quiz_custom_tests.title
		WHERE quiz_custom_tests.questions=EXCLUDED.questions
		RETURNING id, title`, title, string(encoded)).Scan(&id, &title)
	if errors.Is(err, sql.ErrNoRows) {
		return problem{409, "Тест с таким названием уже существует. Укажите другое название."}
	}
	if err != nil {
		return err
	}
	writeJSON(w, 201, testOption{ID: customTestPrefix + strconv.FormatInt(id, 10), Title: title, Total: len(bank), Custom: true})
	return nil
}
