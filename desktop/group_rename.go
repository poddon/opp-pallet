package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

func (a *app) renameGroup(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Code string `json:"code"`
		Direction string `json:"direction"`
		Number string `json:"number"`
	}
	if err := readJSON(w, r, &req); err != nil {
		return err
	}
	name := normalize(req.Direction)
	number := strings.TrimSpace(req.Number)
	if !validLength(req.Code, 80) || !validLength(name, 75) || !groupNumber.MatchString(number) {
		return problem{400, "Укажите направление и номер группы в формате 26-1"}
	}
	ctx := r.Context()
	catalogue, err := a.directionList(ctx)
	if err != nil {
		return err
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var previous string
	err = tx.QueryRowContext(ctx, "SELECT code FROM quiz_groups WHERE code=$1 FOR UPDATE", req.Code).Scan(&previous)
	if errors.Is(err, sql.ErrNoRows) {
		return problem{404, "Группа не найдена. Обновите список."}
	}
	if err != nil {
		return err
	}
	selected, exists := lookupDirection(catalogue, name)
	if !exists {
		saved, err := saveCustomDirection(ctx, tx, name)
		if err != nil {
			return err
		}
		selected = direction{Name: saved, Code: saved}
	}
	next := selected.Code + "-" + number
	if !validLength(next, 80) {
		return problem{400, "Сократите название направления"}
	}
	if next != previous {
		var inserted string
		err := tx.QueryRowContext(ctx, `INSERT INTO quiz_groups(code) VALUES ($1)
			ON CONFLICT DO NOTHING RETURNING code`, next).Scan(&inserted)
		if errors.Is(err, sql.ErrNoRows) {
			return problem{409, "Группа с таким направлением и номером уже существует"}
		}
		if err != nil {
			return err
		}
		for _, query := range []string{
			"UPDATE quiz_assignments SET group_code=$2 WHERE group_code=$1",
			"UPDATE quiz_live SET group_code=$2 WHERE group_code=$1",
			`UPDATE quiz_results r SET group_code=$2 WHERE group_code=$1 OR
			  (upper(regexp_replace(btrim(group_code), '[[:space:]]+', ' ', 'g'))=$1
			   AND NOT EXISTS (SELECT 1 FROM quiz_groups g WHERE g.code=r.group_code))`,
		} {
			if _, err := tx.ExecContext(ctx, query, previous, next); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM quiz_groups WHERE code=$1", previous); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]string{"code": next})
	return nil
}
