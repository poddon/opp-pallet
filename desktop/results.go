package main

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
)

type resultRow struct {
	ID string `json:"id"`
	Date string `json:"date"`
	Time string `json:"time"`
	Name string `json:"name"`
	Group string `json:"group"`
	Test string `json:"test"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Percent int `json:"percent"`
	Archived bool `json:"archived"`
}

const resultCTE = `WITH result AS (
	SELECT l.session_id AS id,
	to_char(l.finished_at AT TIME ZONE 'Europe/Moscow','DD.MM.YYYY') AS date,
	to_char(l.finished_at AT TIME ZONE 'Europe/Moscow','HH24:MI:SS') AS time,
	l.name, l.group_code, a.title, a.test_id, l.status,
	CASE WHEN l.status='СПИСЫВАНИЕ' THEN coalesce(l.cheat_reason, 'Уход со страницы (другая вкладка или свёрнутый браузер)') ELSE '' END AS reason,
	CASE WHEN l.status='СПИСЫВАНИЕ' THEN 0 ELSE coalesce(round(100.0 *
		(SELECT count(*) FROM quiz_answers v WHERE v.session_id=l.session_id AND v.correct) /
		nullif(l.total,0))::int, 0) END AS pct,
	l.finished_at AS event_at, false AS archived, l.question_set
	FROM quiz_live l JOIN quiz_assignments a ON a.id=l.assignment_id WHERE l.finished_at IS NOT NULL
	UNION ALL
	SELECT coalesce(fields->>'id', fields->>'submission_id'), to_char(created_at AT TIME ZONE 'Europe/Moscow','DD.MM.YYYY'),
	to_char(created_at AT TIME ZONE 'Europe/Moscow','HH24:MI:SS'),
	coalesce(fields->>'student_name', fields->>'name'),
	coalesce((SELECT g.code FROM quiz_groups g WHERE g.code=r.group_code),
		upper(regexp_replace(btrim(group_code), '[[:space:]]+', ' ', 'g'))),
	'Архивный тест', 'archive', CASE WHEN status='Тест закрыт' THEN 'Пройден' ELSE status END, '', round(pct)::int, created_at, true, NULL::jsonb
	FROM quiz_results r CROSS JOIN LATERAL (SELECT to_jsonb(r) AS fields) legacy
)`

func (a *app) results(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	// Group, test and status accept several values: ?group=A&group=B matches either group.
	many := func(key string) ([]string, error) {
		values := []string{}
		for _, v := range q[key] {
			if v == "" {
				continue
			}
			if !validLength(v, 160) || len(values) >= 200 {
				return nil, problem{400, "Некорректный фильтр"}
			}
			values = append(values, v)
		}
		return values, nil
	}
	groups, err := many("group")
	if err != nil {
		return err
	}
	tests, err := many("test")
	if err != nil {
		return err
	}
	statuses, err := many("status")
	if err != nil {
		return err
	}
	args := []any{strings.TrimSpace(q.Get("name")), pq.Array(groups), pq.Array(tests), pq.Array(statuses)}
	module := q.Get("module")
	source := "result"
	if module != "" {
		var title string
		for name, label := range a.moduleLabel {
			if label == module {
				title = name
				break
			}
		}
		if title == "" {
			return problem{400, "Неизвестный модуль"}
		}
		var legacyQuestions []string
		for text, name := range a.moduleOf {
			if name == title {
				legacyQuestions = append(legacyQuestions, text)
			}
		}
		args = append(args, title, pq.Array(legacyQuestions))
		source = `(
			SELECT id,date,time,name,group_code,title,test_id,status,reason,event_at,archived,
			CASE WHEN status='СПИСЫВАНИЕ' THEN 0
				ELSE round(100.0 * module_score.correct / nullif(module_score.total,0))::int END AS pct
			FROM result
			CROSS JOIN LATERAL (
				SELECT count(*) AS total, count(*) FILTER (WHERE v.correct) AS correct
				FROM jsonb_array_elements(CASE WHEN jsonb_typeof(result.question_set)='array' THEN result.question_set END) WITH ORDINALITY AS q(item, position)
				LEFT JOIN quiz_answers v ON v.session_id=result.id AND v.question=q.position
				WHERE q.item->>'m'=$5 OR (coalesce(q.item->>'m','')='' AND q.item->>'q'=ANY($6::text[]))
			) AS module_score
			WHERE module_score.total > 0
		) AS scoped`
	}
	query := resultCTE + " SELECT id,date,time,name,group_code,title,status,reason,pct,archived FROM " + source + `
		WHERE ($1='' OR strpos(lower(name), lower($1)) > 0)
		AND (cardinality($2::text[])=0 OR group_code=ANY($2::text[]))
		AND (cardinality($3::text[])=0 OR test_id=ANY($3::text[]))
		AND (cardinality($4::text[])=0 OR status=ANY($4::text[]))`
	for _, filter := range []struct{ name, condition string }{
		{"from", " AND event_at >= $%d"},
		{"to", " AND event_at < $%d"},
	} {
		input := q.Get(filter.name)
		if input == "" {
			continue
		}
		day, err := time.ParseInLocation("2006-01-02",input,time.FixedZone("MSK",3*60*60))
		if err != nil {
			return problem{400,"Некорректный период"}
		}
		if filter.name == "to" {
			day = day.AddDate(0,0,1)
		}
		args = append(args,day)
		query += fmt.Sprintf(filter.condition,len(args))
	}
	minimum, maximum := 0, 100
	for _, bound := range []struct {
		name string
		value *int
	}{{"scoreMin", &minimum}, {"scoreMax", &maximum}} {
		if raw := q.Get(bound.name); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil || value < 0 || value > 100 {
				return problem{400, "Укажите результат от 0 до 100%"}
			}
			*bound.value = value
		}
	}
	if minimum > maximum {
		return problem{400, "Минимальный результат не может превышать максимальный"}
	}
	if q.Get("scoreMin") != "" || q.Get("scoreMax") != "" {
		query += fmt.Sprintf(" AND pct BETWEEN $%d AND $%d", len(args)+1, len(args)+2)
		args = append(args, minimum, maximum)
	}
	const newest = "event_at DESC"
	order := newest
	switch q.Get("sort") {
	case "", "newest":
	case "oldest":
		order = "event_at ASC"
	case "scoreDesc":
		order = "pct DESC, event_at DESC"
	case "scoreAsc":
		order = "pct ASC, event_at DESC"
	case "name":
		order = "lower(name), event_at DESC"
	default:
		return problem{400, "Некорректная сортировка"}
	}
	format := q.Get("format")
	download := format == "xlsx" || format == "statement" || format == "statsxlsx"
	if download {
		args = append(args, flagged)
		query += fmt.Sprintf(" AND status <> $%d", len(args))
	}
	if format == "statement" {
		// The statement keeps the latest result for each student.
		order = newest
	}
	query += " ORDER BY " + order + ", archived, id DESC"
	const pageSize = 100
	page := 1
	export := download || format == "stats"
	if !export {
		if raw := q.Get("page"); raw != "" {
			var err error
			page, err = strconv.Atoi(raw)
			if err != nil || page < 1 || page > 1000000 {
				return problem{400,"Некорректный номер страницы"}
			}
		}
		query += fmt.Sprintf(" LIMIT %d OFFSET $%d", pageSize+1, len(args)+1)
		args = append(args,(page-1)*pageSize)
	}
	rows, err := a.db.QueryContext(r.Context(),query,args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []resultRow{}
	for rows.Next() {
		var item resultRow
		if err := rows.Scan(&item.ID,&item.Date,&item.Time,&item.Name,&item.Group,&item.Test,&item.Status,&item.Reason,&item.Percent,&item.Archived); err != nil {
			return err
		}
		items = append(items,item)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if export {
		if format == "stats" {
			summary, err := a.stats(r.Context(), items, module)
			if err != nil {
				return err
			}
			writeJSON(w, 200, summary)
			return nil
		}
		var body []byte
		name, display := "OPP-results.xlsx", "Результаты ОПП.xlsx"
		if format == "statsxlsx" {
			summary, err := a.stats(r.Context(), items, module)
			if err != nil {
				return err
			}
			body, err = workbook(statsSheets(summary))
			if err != nil {
				return err
			}
			name, display = "OPP-stats.xlsx", "Статистика ОПП.xlsx"
		} else if format == "statement" {
			if len(items) == 0 {
				return problem{404, "Нет результатов для ведомости. Измените фильтры."}
			}
			body, err = statement(items, module)
			name, display = "Vedomost-OPP.xlsx", "Ведомость ОПП.xlsx"
			if err == nil && r.Method == http.MethodPost {
				id, logErr := a.recordStatement(r.Context(), items)
				if logErr != nil {
					return logErr
				}
				name = fmt.Sprintf("Vedomost-OPP-%d.xlsx", id)
				display = fmt.Sprintf("Ведомость ОПП №%d.xlsx", id)
			}
		} else if format == "xlsx" {
			body, err = a.exportResults(r.Context(), items, module)
		}
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type","application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition",`attachment; filename="`+name+`"; filename*=UTF-8''`+url.PathEscape(display))
		_, err = w.Write(body)
		return err
	}
	more := len(items)>pageSize
	if more {
		items=items[:pageSize]
	}
	writeJSON(w,200,map[string]any{"rows":items,"page":page,"more":more})
	return nil
}

type questionAnswer struct {
	Number int `json:"number"` // position in the student's attempt
	Module string `json:"module"`
	Text string `json:"text"`
	Expected string `json:"expected"`
	Selected string `json:"selected,omitempty"`
	Correct bool `json:"correct"`
}

type moduleScore struct {
	Module string `json:"module"`
	Correct int `json:"correct"`
	Wrong int `json:"wrong"`
	Empty int `json:"empty"`
	Total int `json:"total"`
}

func verdict(q questionAnswer) string {
	switch {
	case q.Selected == "":
		return "Без ответа"
	case q.Correct:
		return "Правильно"
	}
	return "Неправильно"
}

// attemptAnswers returns every question in the order it appeared in the attempt,
// with the student's choice and whether it was right.
func (a *app) attemptAnswers(ctx context.Context, ids []string) (map[string][]questionAnswer, error) {
	out := map[string][]questionAnswer{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := a.db.QueryContext(ctx, `SELECT session_id, question_set FROM quiz_live
		WHERE session_id=ANY($1::text[]) AND question_set IS NOT NULL`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	banks := map[string][]question{}
	for rows.Next() {
		var id string
		var bank []byte
		if err := rows.Scan(&id, &bank); err != nil {
			rows.Close()
			return nil, err
		}
		var qs []question
		if err := json.Unmarshal(bank, &qs); err != nil {
			rows.Close()
			return nil, err
		}
		banks[id] = qs
		list := make([]questionAnswer, len(qs))
		for k, q := range qs {
			list[k] = questionAnswer{Number: k + 1, Module: a.moduleFor(q), Text: q.Text, Expected: q.Choices[q.Correct]}
		}
		out[id] = list
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.db.QueryContext(ctx, `SELECT session_id,question,choice,correct FROM quiz_answers
		WHERE session_id=ANY($1::text[])`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var pos int
		var choice sql.NullInt64
		var right bool
		if err := rows.Scan(&id, &pos, &choice, &right); err != nil {
			return nil, err
		}
		qs, list := banks[id], out[id] // still in attempt order here
		if pos < 1 || pos > len(list) || !choice.Valid || int(choice.Int64) >= len(qs[pos-1].Choices) {
			continue
		}
		list[pos-1].Selected = qs[pos-1].Choices[choice.Int64]
		list[pos-1].Correct = right
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func scores(list []questionAnswer) []moduleScore {
	byModule := map[string]int{}
	out := []moduleScore{}
	for _, q := range list {
		i, exists := byModule[q.Module]
		if !exists {
			i = len(out)
			byModule[q.Module] = i
			out = append(out, moduleScore{Module: q.Module})
		}
		m := &out[i]
		m.Total++
		switch verdict(q) {
		case "Правильно":
			m.Correct++
		case "Неправильно":
			m.Wrong++
		default:
			m.Empty++
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Module < out[j].Module })
	return out
}

func (a *app) answers(w http.ResponseWriter,r *http.Request) error {
	id := r.PathValue("id")
	if !validToken(id) {
		return problem{404,"Попытка не найдена"}
	}
	ctx := r.Context()
	var name, group, title, status string
	var reason sql.NullString
	err := a.db.QueryRowContext(ctx,`SELECT l.name,l.group_code,a.title,l.status,l.cheat_reason FROM quiz_live l
		JOIN quiz_assignments a ON a.id=l.assignment_id WHERE l.session_id=$1 AND l.finished_at IS NOT NULL`,id).
		Scan(&name,&group,&title,&status,&reason)
	if errors.Is(err,sql.ErrNoRows) {
		return problem{404,"Попытка не найдена"}
	}
	if err != nil {
		return err
	}
	all, err := a.attemptAnswers(ctx, []string{id})
	if err != nil {
		return err
	}
	list := all[id]
	if list == nil {
		list = []questionAnswer{}
	}
	why := ""
	if status == flagged {
		why = reason.String
		if why == "" {
			why = cheatReasons["tab"]
		}
	}
	writeJSON(w,200,map[string]any{"name":name,"group":group,"title":title,"status":status,"reason":why,
		"answers":list,"modules":scores(list)})
	return nil
}

type sheetData struct {
	name string
	rows [][]any // string or int cells
	widths []int // column widths in characters
	merges []string // merged cell ranges in the answer blocks
	rowStyles map[int]int // style overrides by zero-based row index
	printAreas []string // absolute cell ranges, one per printed attempt
}

func workbook(sheets []sheetData) ([]byte,error) {
	var buf bytes.Buffer
	book := zip.NewWriter(&buf)
	types := `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`
	list := `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><bookViews><workbookView/></bookViews><sheets>`
	rels := `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdStyles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`
	parts := map[string]string{}
	var printNames strings.Builder
	for k, sh := range sheets {
		n := k + 1
		types += fmt.Sprintf(`<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, n)
		var name bytes.Buffer
		xml.EscapeText(&name, []byte(sh.name))
		list += fmt.Sprintf(`<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, name.String(), n, n)
		rels += fmt.Sprintf(`<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, n, n)
		var sheet bytes.Buffer
		sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
		if len(sh.printAreas) > 0 {
			quotedName := "'" + strings.ReplaceAll(sh.name, "'", "''") + "'!"
			areas := make([]string, len(sh.printAreas))
			for i, area := range sh.printAreas {
				areas[i] = quotedName + area
			}
			fmt.Fprintf(&printNames, `<definedName name="_xlnm.Print_Area" localSheetId="%d">`, k)
			xml.EscapeText(&printNames, []byte(strings.Join(areas, ",")))
			printNames.WriteString("</definedName>")
			sheet.WriteString(`<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr>`)
		}
		sheet.WriteString(`<sheetViews><sheetView showGridLines="0" workbookViewId="0">`)
		if len(sh.merges) == 0 {
			sheet.WriteString(`<pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/>`)
		}
		sheet.WriteString("</sheetView></sheetViews>")
		if len(sh.widths) > 0 {
			sheet.WriteString("<cols>")
			for k, w := range sh.widths {
				fmt.Fprintf(&sheet, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, k+1, k+1, w)
			}
			sheet.WriteString("</cols>")
		}
		sheet.WriteString("<sheetData>")
		width := 0
		for rowIndex, row := range sh.rows {
			width = max(width, len(row))
			style, custom := sh.rowStyles[rowIndex]
			if !custom {
				style = workbookBody
				if rowIndex == 0 {
					style = workbookHeader
				}
			}
			switch style {
			case workbookHeader:
				sheet.WriteString(`<row ht="23" customHeight="1">`)
			case workbookTitle:
				sheet.WriteString(`<row ht="28" customHeight="1">`)
			case workbookMetadata:
				sheet.WriteString(`<row ht="29" customHeight="1">`)
			default:
				sheet.WriteString("<row>")
			}
			for _, value := range row {
				switch v := value.(type) {
				case int:
					fmt.Fprintf(&sheet, `<c s="%d"><v>%d</v></c>`, style, v)
				case float64:
					fmt.Fprintf(&sheet, `<c s="%d"><v>%s</v></c>`, style, strconv.FormatFloat(v, 'f', -1, 64))
				case nil:
					fmt.Fprintf(&sheet, `<c s="%d"/>`, style)
				default:
					fmt.Fprintf(&sheet, `<c s="%d" t="inlineStr"><is><t xml:space="preserve">`, style)
					xml.EscapeText(&sheet, []byte(fmt.Sprint(v)))
					sheet.WriteString("</t></is></c>")
				}
			}
			sheet.WriteString("</row>")
		}
		sheet.WriteString("</sheetData>")
		if len(sh.merges) > 0 {
			fmt.Fprintf(&sheet, `<mergeCells count="%d">`, len(sh.merges))
			for _, ref := range sh.merges {
				fmt.Fprintf(&sheet, `<mergeCell ref="%s"/>`, ref)
			}
			sheet.WriteString("</mergeCells>")
		} else if width > 0 && len(sh.rows) > 0 {
			fmt.Fprintf(&sheet, `<autoFilter ref="A1:%s%d"/>`, column(width), len(sh.rows))
		}
		if len(sh.printAreas) > 0 {
			sheet.WriteString(`<pageMargins left="0.35" right="0.35" top="0.4" bottom="0.4" header="0" footer="0"/>`)
			sheet.WriteString(`<pageSetup paperSize="9" orientation="landscape" fitToWidth="1" fitToHeight="2"/>`)
		}
		sheet.WriteString("</worksheet>")
		parts[fmt.Sprintf("xl/worksheets/sheet%d.xml", n)] = sheet.String()
	}
	list += "</sheets>"
	if printNames.Len() > 0 {
		list += "<definedNames>" + printNames.String() + "</definedNames>"
	}
	files := []struct{name,body string}{
		{"[Content_Types].xml", types + `</Types>`},
		{"_rels/.rels",`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", list + `</workbook>`},
		{"xl/_rels/workbook.xml.rels", rels + `</Relationships>`},
		{"xl/styles.xml", resultsWorkbookStyles},
	}
	for k := range sheets {
		name := fmt.Sprintf("xl/worksheets/sheet%d.xml", k+1)
		files = append(files, struct{name,body string}{name, parts[name]})
	}
	for _, item := range files {
		f,err := book.Create(item.name)
		if err != nil {
			return nil,err
		}
		if _,err := fmt.Fprint(f,item.body); err != nil {
			return nil,err
		}
	}
	if err := book.Close(); err != nil {
		return nil,err
	}
	return buf.Bytes(),nil
}

const (
	workbookHeader = 1
	workbookBody = 2
	workbookTitle = 3
	workbookMetadata = 4
)

const resultsWorkbookStyles = `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<fonts count="3">
  <font><sz val="11"/><color rgb="FF242424"/><name val="Calibri"/></font>
  <font><b/><sz val="11"/><color rgb="FF242424"/><name val="Calibri"/></font>
  <font><b/><sz val="16"/><color rgb="FF242424"/><name val="Calibri"/></font>
</fonts>
<fills count="3">
  <fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill>
  <fill><patternFill patternType="solid"><fgColor rgb="FFF0F0F0"/><bgColor indexed="64"/></patternFill></fill>
</fills>
<borders count="3"><border><left/><right/><top/><bottom/><diagonal/></border>
  <border><left/><right/><top/><bottom style="thin"><color rgb="FFDADADA"/></bottom><diagonal/></border>
  <border><left/><right/><top/><bottom style="thin"><color rgb="FF9C9C9C"/></bottom><diagonal/></border>
</borders>
<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
<cellXfs count="5">
  <xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
  <xf numFmtId="0" fontId="1" fillId="2" borderId="2" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>
  <xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment vertical="top" wrapText="1"/></xf>
  <xf numFmtId="0" fontId="2" fillId="0" borderId="0" xfId="0" applyFont="1" applyAlignment="1"><alignment vertical="center"/></xf>
  <xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>
</cellXfs>
<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>
</styleSheet>`

func column(n int) string {
	name := ""
	for n > 0 {
		n--
		name = string(rune('A'+n%26)) + name
		n /= 26
	}
	return name
}

// exportResults builds the Excel file: a summary with a score per module and
// an answer sheet with an identifying heading above each attempt.
func (a *app) exportResults(ctx context.Context, items []resultRow, module string) ([]byte, error) {
	ids := []string{}
	for _, row := range items {
		if !row.Archived {
			ids = append(ids, row.ID)
		}
	}
	answers, err := a.attemptAnswers(ctx, ids)
	if err != nil {
		return nil, err
	}
	head := []any{"Дата", "Время", "ФИО", "Группа", "Тест", "Результат, %", "Статус", "Причина списывания"}
	modules := a.modules
	if module != "" {
		modules = []string{module}
		head[5] = module + ", %"
	}
	for _, m := range modules {
		head = append(head, m+": правильно", m+": неправильно", m+": без ответа")
	}
	summary := [][]any{head}
	detailHead := []any{"№", "Вопрос", "Модуль", "Ответ студента", "Правильный ответ", "Итог"}
	detail := sheetData{
		name: "Ответы по порядку",
		widths: []int{8, 64, 15, 33, 38, 17},
		rowStyles: map[int]int{},
	}
	for _, row := range items {
		line := []any{row.Date, row.Time, row.Name, row.Group, row.Test, row.Percent, row.Status, row.Reason}
		list := answers[row.ID]
		byModule := map[string]moduleScore{}
		for _, m := range scores(list) {
			byModule[m.Module] = m
		}
		for _, m := range modules {
			if row.Archived {
				line = append(line, nil, nil, nil)
				continue
			}
			s := byModule[m]
			line = append(line, s.Correct, s.Wrong, s.Empty)
		}
		summary = append(summary, line)
		if len(list) == 0 {
			continue
		}
		if len(detail.rows) > 0 {
			detail.rows = append(detail.rows, nil)
		}
		firstRow := len(detail.rows) + 1
		detail.rowStyles[firstRow-1] = workbookTitle
		detail.rowStyles[firstRow] = workbookMetadata
		detail.rowStyles[firstRow+1] = workbookMetadata
		detail.rowStyles[firstRow+2] = workbookHeader
		detail.rows = append(detail.rows,
			[]any{row.Name},
			[]any{"Группа: " + row.Group, nil, "Тест: " + row.Test, nil, "Дата: " + row.Date, nil},
			[]any{fmt.Sprintf("Результат: %d%%", row.Percent), nil, "Статус: " + row.Status, nil, "Время: " + row.Time, nil},
			detailHead)
		detail.merges = append(detail.merges, fmt.Sprintf("A%d:F%d", firstRow, firstRow))
		for rowNumber := firstRow + 1; rowNumber <= firstRow+2; rowNumber++ {
			for _, pair := range [...]string{"AB", "CD", "EF"} {
				detail.merges = append(detail.merges, fmt.Sprintf("%c%d:%c%d", pair[0], rowNumber, pair[1], rowNumber))
			}
		}
		for _, q := range list {
			if module == "" || q.Module == module {
				detail.rows = append(detail.rows, []any{q.Number, q.Text, q.Module, q.Selected, q.Expected, verdict(q)})
			}
		}
		detail.printAreas = append(detail.printAreas, fmt.Sprintf("$A$%d:$%s$%d", firstRow, column(len(detailHead)), len(detail.rows)))
	}
	if len(detail.rows) == 0 {
		detail.rows = [][]any{detailHead}
	}
	summaryWidths := []int{12, 10, 32, 34, 22, 14, 17, 40}
	for range modules {
		summaryWidths = append(summaryWidths, 16, 16, 16)
	}
	overview, err := a.stats(ctx, items, module)
	if err != nil {
		return nil, err
	}
	sheets := append([]sheetData{{name: "Результаты", rows: summary, widths: summaryWidths}}, statsSheets(overview)...)
	return workbook(append(sheets, detail))
}
