package main

import (
	"context"
	"net/http"
	"regexp"
	"strings"
)

// The public Alabuga Polytech catalogue: https://polytech-alabuga.ru/sitemap
var directions = []string{
	"Аэронавигация и программирование БПЛА",
	"Бизнес-информатика на платформе 1С",
	"Биотехнологии",
	"Лабораторный химический анализ",
	"Лечебное дело и медицинская техника",
	"Международная педагогика",
	"Микроэлектроника",
	"Программирование станков с ЧПУ",
	"Промышленная автоматика",
	"Промышленная безопасность",
	"Промышленная робототехника",
	"Промышленное оборудование. Запорно-регулирующая арматура и насосы",
	"Промышленное оборудование. КИПиА",
	"Промышленное оборудование. Сварочные технологии",
	"Экономика и управление проектом",
	"Электромонтаж и эксплуатация низковольтного оборудования",
	"Юриспруденция и управление рисками",
	"BIM-проектирование",
	"FPV (оператор БПЛА)",
	"WEB-программирование",
	"WEB-программирование. Информационная безопасность",
}

var groupNumber = regexp.MustCompile(`^[0-9]{2}-[1-9][0-9]*$`)

type programGroup struct {
	Direction string `json:"direction"`
	Number    string `json:"number"`
}

func (g programGroup) code() string {
	if !groupNumber.MatchString(g.Number) {
		return ""
	}
	code := strings.ToUpper(g.Direction + " " + g.Number)
	if !validLength(code, 80) {
		return ""
	}
	return code
}

func (a *app) directionList(ctx context.Context) ([]string, error) {
	rows, err := a.db.QueryContext(ctx, "SELECT name FROM quiz_custom_directions ORDER BY name_key")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := append([]string(nil), directions...)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func (a *app) addDirection(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &req); err != nil {
		return err
	}
	name := normalize(req.Name)
	if !validLength(name, 75) {
		return problem{400, "Введите название направления длиной до 75 символов"}
	}
	key := strings.ToLower(name)
	for _, builtIn := range directions {
		if key == strings.ToLower(builtIn) {
			writeJSON(w, 200, map[string]string{"name": builtIn})
			return nil
		}
	}
	// A repeated save returns the spelling that is already in the catalogue.
	err := a.db.QueryRowContext(r.Context(), `INSERT INTO quiz_custom_directions (name_key, name)
		VALUES ($1, $2) ON CONFLICT (name_key) DO UPDATE SET name=quiz_custom_directions.name
		RETURNING name`, key, name).Scan(&name)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]string{"name": name})
	return nil
}
