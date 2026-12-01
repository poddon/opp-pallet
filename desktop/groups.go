package main

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"strings"
)

type direction struct {
	Name string `json:"name"` // full name from the Alabuga Polytech catalogue
	Code string `json:"code"` // prefix of the group name, as in the paper statements
}

// The public Alabuga Polytech catalogue: https://polytech-alabuga.ru/sitemap
// Seven directions use the short names from the statements ("1C-26-8", "Электромонтаж-26-2";
// "1C" with the Latin C). The others have no agreed short name and keep the full one.
var directions = []direction{
	{"Аэронавигация и программирование БПЛА", "БПЛА"},
	{"Бизнес-информатика на платформе 1С", "1C"},
	{"Биотехнологии", "Биотехнологии"},
	{"Лабораторный химический анализ", "Лабораторный химический анализ"},
	{"Лечебное дело и медицинская техника", "Лечебное дело и медицинская техника"},
	{"Международная педагогика", "Международная педагогика"},
	{"Микроэлектроника", "Микроэлектроника"},
	{"Программирование станков с ЧПУ", "ЧПУ"},
	{"Промышленная автоматика", "Промышленная автоматика"},
	{"Промышленная безопасность", "ПромБез"},
	{"Промышленная робототехника", "Промышленная робототехника"},
	{"Промышленное оборудование. Запорно-регулирующая арматура и насосы", "ЗРА"},
	{"Промышленное оборудование. КИПиА", "Промышленное оборудование. КИПиА"},
	{"Промышленное оборудование. Сварочные технологии", "Промышленное оборудование. Сварочные технологии"},
	{"Экономика и управление проектом", "Экономика и управление проектом"},
	{"Электромонтаж и эксплуатация низковольтного оборудования", "Электромонтаж"},
	{"Юриспруденция и управление рисками", "Юриспруденция и управление рисками"},
	{"BIM-проектирование", "BIM-проектирование"},
	{"FPV (оператор БПЛА)", "FPV (оператор БПЛА)"},
	{"WEB-программирование", "WEB"},
	{"WEB-программирование. Информационная безопасность", "WEB-программирование. Информационная безопасность"},
}

// Group number: two-digit year and the group number, e.g. "26-8".
var groupNumber = regexp.MustCompile(`^[0-9]{2}-[1-9][0-9]?$`)
var groupSuffix = regexp.MustCompile(`^(.*\S)[\s-]+([0-9]{2}-[0-9]+)$`)

type programGroup struct {
	Direction string `json:"direction"`
	Number    string `json:"number"`
}

func findDirection(name string) (direction, bool) {
	return lookupDirection(directions, name)
}

func lookupDirection(catalogue []direction, name string) (direction, bool) {
	name = normalize(name)
	for _, d := range catalogue {
		if strings.EqualFold(name, d.Name) || strings.EqualFold(name, d.Code) {
			return d, true
		}
	}
	return direction{}, false
}

func (g programGroup) code() string {
	return g.codeIn(directions)
}

func (g programGroup) codeIn(catalogue []direction) string {
	d, ok := lookupDirection(catalogue, g.Direction)
	if !ok || !groupNumber.MatchString(g.Number) {
		return ""
	}
	code := d.Code + "-" + g.Number
	if !validLength(code, 80) {
		return ""
	}
	return code
}

type catalogueDirection struct {
	direction
	removed bool
}

type directionReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func directionCatalogue(ctx context.Context, db directionReader) ([]catalogueDirection, error) {
	rows, err := db.QueryContext(ctx, `SELECT name, name, false, false FROM quiz_custom_directions
		UNION ALL SELECT code, name, removed, true FROM quiz_direction_overrides
		ORDER BY 4, 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	catalogue := make([]catalogueDirection, 0, len(directions))
	index := map[string]int{}
	for _, d := range directions {
		index[d.Code] = len(catalogue)
		catalogue = append(catalogue, catalogueDirection{direction: d})
	}
	for rows.Next() {
		var d catalogueDirection
		var override bool
		if err := rows.Scan(&d.Code, &d.Name, &d.removed, &override); err != nil {
			return nil, err
		}
		if override {
			if i, ok := index[d.Code]; ok {
				catalogue[i] = d
			}
		} else {
			index[d.Code] = len(catalogue)
			catalogue = append(catalogue, d)
		}
	}
	return catalogue, rows.Err()
}

func (a *app) directionList(ctx context.Context) ([]direction, error) {
	catalogue, err := directionCatalogue(ctx, a.db)
	if err != nil {
		return nil, err
	}
	active := make([]direction, 0, len(catalogue))
	for _, d := range catalogue {
		if !d.removed {
			active = append(active, d.direction)
		}
	}
	return active, nil
}

func (a *app) addDirection(w http.ResponseWriter, r *http.Request) error {
	return a.changeDirection(w, r, "add")
}

func (a *app) renameDirection(w http.ResponseWriter, r *http.Request) error {
	return a.changeDirection(w, r, "rename")
}

func (a *app) removeDirection(w http.ResponseWriter, r *http.Request) error {
	return a.changeDirection(w, r, "remove")
}

func (a *app) changeDirection(w http.ResponseWriter, r *http.Request, action string) error {
	var req struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &req); err != nil {
		return err
	}
	name := normalize(req.Name)
	if action != "remove" && !validLength(name, 75) {
		return problem{400, "Введите название направления длиной до 75 символов"}
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "LOCK TABLE quiz_direction_overrides IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	catalogue, err := directionCatalogue(ctx, tx)
	if err != nil {
		return err
	}
	var target catalogueDirection
	for _, d := range catalogue {
		if action == "add" {
			if strings.EqualFold(name, d.Name) || strings.EqualFold(name, d.Code) {
				target = d
				break
			}
		} else if strings.EqualFold(req.Code, d.Code) {
			target = d
		}
	}
	if action == "add" && target.Code == "" {
		saved, err := saveCustomDirection(ctx, tx, name)
		if err != nil {
			return err
		}
		target.direction = direction{Name: saved, Code: saved}
	} else {
		if target.Code == "" || (target.removed && action == "rename") {
			return problem{404, "Направление не найдено"}
		}
		if action == "rename" {
			for _, d := range catalogue {
				if d.Code != target.Code && (strings.EqualFold(name, d.Code) || strings.EqualFold(name, d.Name)) {
					return problem{409, "Направление с таким названием уже существует"}
				}
			}
			target.Name = name
		}
		if action != "add" || target.removed {
			if _, err := tx.ExecContext(ctx, `INSERT INTO quiz_direction_overrides(code, name, removed)
				VALUES ($1, $2, $3) ON CONFLICT (code) DO UPDATE SET name=EXCLUDED.name, removed=EXCLUDED.removed`,
				target.Code, target.Name, action == "remove"); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if action == "remove" {
		w.WriteHeader(http.StatusNoContent)
	} else {
		writeJSON(w, 200, target.direction)
	}
	return nil
}

type directionWriter interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func saveCustomDirection(ctx context.Context, db directionWriter, name string) (string, error) {
	err := db.QueryRowContext(ctx, `INSERT INTO quiz_custom_directions (name_key, name)
		VALUES ($1, $2) ON CONFLICT (name_key) DO UPDATE SET name=quiz_custom_directions.name
		RETURNING name`, strings.ToLower(name), name).Scan(&name)
	return name, err
}
