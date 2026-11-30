package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/lib/pq"
)

const maxStatementUpload = 15 << 20

type statementRecord struct {
	ID int64 `json:"id"`
	Groups []string `json:"groups"`
	Exported time.Time `json:"exported"`
	Signed *time.Time `json:"signed"`
	Uploaded *time.Time `json:"uploaded"`
}

func (a *app) recordStatement(ctx context.Context, items []resultRow) (int64, error) {
	codes := make([]string, len(items))
	for i, row := range items {
		codes[i] = row.Group
	}
	slices.Sort(codes)
	codes = slices.Compact(codes)
	var id int64
	err := a.db.QueryRowContext(ctx, `INSERT INTO quiz_statement_exports (group_codes)
		VALUES ($1) RETURNING id`, pq.Array(codes)).Scan(&id)
	return id, err
}

func (a *app) listStatements(w http.ResponseWriter, r *http.Request) error {
	rows, err := a.db.QueryContext(r.Context(), `SELECT id, group_codes, exported_at, signed_at, uploaded_at
		FROM quiz_statement_exports ORDER BY id DESC`)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []statementRecord{}
	for rows.Next() {
		var record statementRecord
		if err := rows.Scan(&record.ID, pq.Array(&record.Groups), &record.Exported, &record.Signed, &record.Uploaded); err != nil {
			return err
		}
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (a *app) exportStatement(w http.ResponseWriter, r *http.Request) error {
	var empty struct{}
	if err := readJSON(w, r, &empty); err != nil {
		return err
	}
	query := r.URL.Query()
	query.Set("format", "statement")
	r.URL.RawQuery = query.Encode()
	return a.results(w, r)
}

func statementID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, problem{400, "Некорректный номер ведомости"}
	}
	return id, nil
}

func (a *app) signStatement(w http.ResponseWriter, r *http.Request) error {
	id, err := statementID(r)
	if err != nil {
		return err
	}
	var empty struct{}
	if err := readJSON(w, r, &empty); err != nil {
		return err
	}
	err = a.db.QueryRowContext(r.Context(), `UPDATE quiz_statement_exports
		SET signed_at=COALESCE(signed_at, clock_timestamp()) WHERE id=$1 RETURNING id`, id).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return problem{404, "Ведомость не найдена"}
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var statementFileExtensions = map[string]string{
	"application/pdf": ".pdf",
	"image/jpeg": ".jpg",
	"image/png": ".png",
}

func (a *app) uploadStatement(w http.ResponseWriter, r *http.Request) error {
	id, err := statementID(r)
	if err != nil {
		return err
	}
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		return problem{415, "Ожидается файл"}
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxStatementUpload))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return problem{413, "Файл должен быть не больше 15 МБ"}
		}
		return problem{400, "Не удалось прочитать файл"}
	}
	fileType := http.DetectContentType(data)
	if statementFileExtensions[fileType] == "" {
		return problem{415, "Загрузите PDF, JPG или PNG"}
	}
	err = a.db.QueryRowContext(r.Context(), `UPDATE quiz_statement_exports
		SET uploaded_at=clock_timestamp(), file_type=$2, file_data=$3
		WHERE id=$1 AND signed_at IS NOT NULL AND uploaded_at IS NULL RETURNING id`, id, fileType, data).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return problem{409, "Отметьте ведомость как подписанную или проверьте, не загружен ли уже файл"}
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *app) downloadSignedStatement(w http.ResponseWriter, r *http.Request) error {
	id, err := statementID(r)
	if err != nil {
		return err
	}
	var mime string
	var data []byte
	err = a.db.QueryRowContext(r.Context(), `SELECT file_type, file_data FROM quiz_statement_exports
		WHERE id=$1 AND uploaded_at IS NOT NULL`, id).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return problem{404, "Подписанный файл не найден"}
	}
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="Vedomost-OPP-%d%s"`, id, statementFileExtensions[mime]))
	_, _ = w.Write(data)
	return nil
}
