package main

import (
	"archive/zip"
	"bytes"
	"io"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
)

func TestPortalsPostgreSQL(t *testing.T) {
	if os.Getenv("OPP_TEST_POSTGRES") != "1" {
		t.Skip("dedicated PostgreSQL test database not configured")
	}
	ctx := context.Background()
	db, err := openDB(ctx, config{host:"localhost", database:"opp", user:"opp", password:"opp-ci-password", port:5432, sslmode:"disable"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := &app{db:db}
	a.catalog, err = readCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.loadCatalog(); err != nil {
		t.Fatal(err)
	}
	if len(a.catalog) != 5 || a.catalog[0].ID != generalTest || len(a.catalog[0].Questions) != 50 || len(a.modules) != 4 || a.modules[0] != "Модуль 1" || a.modules[3] != "Модуль 4" {
		t.Fatal("expected a general test with all 50 questions from four modules")
	}
	for _, q := range a.catalog[0].Questions {
		if q.Module == "" {
			t.Fatal("general test question without module")
		}
	}
	chosen := a.catalog[0]
	if err := a.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.migrate(ctx); err != nil {
		t.Fatal("repeat migration:",err)
	}
	var seeded int
	if err := db.QueryRow("SELECT count(*) FROM quiz_admins WHERE login=ANY($1)", pq.Array([]string{
		"лукьянчиков егор игоревич", "пышненко кирилл валерьевич", "цурихин дмитрий сергеевич", "ибатуллин богдан альбертович",
	})).Scan(&seeded); err != nil || seeded != 4 {
		t.Fatalf("default administrators: %d %v", seeded, err)
	}
	if err := a.setAdminPassword(ctx, "Тестовый Администратор Ёлкин", "admin-test-password"); err != nil {
		t.Fatal(err)
	}
	web, err := fs.Sub(files,"web")
	if err != nil {
		t.Fatal(err)
	}
	student, admin := a.studentPortal(web), a.adminPortal(web)
	var adminCookie *http.Cookie
	request := func(portal http.Handler, method,path string, body any, status int, decode any) *httptest.ResponseRecorder {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method,path,bytes.NewReader(b))
		if body != nil {
			r.Header.Set("Content-Type","application/json")
		}
		if adminCookie != nil {
			r.AddCookie(adminCookie)
		}
		w := httptest.NewRecorder()
		portal.ServeHTTP(w,r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d (%s)",method,path,w.Code,status,w.Body.String())
		}
		if decode != nil {
			if err := json.Unmarshal(w.Body.Bytes(),decode); err != nil {
				t.Fatal(err)
			}
		}
		return w
	}

	request(student,"GET","/",nil,200,nil)
	request(admin,"GET","/",nil,200,nil)
	for _, asset := range []string{"/brand.css", "/logo-alabuga-white.png", "/robot-blueprint.svg",
		"/manrope-cyrillic.woff2", "/manrope-latin.woff2", "/unbounded-cyrillic.woff2", "/unbounded-latin.woff2"} {
		request(student, "GET", asset, nil, 200, nil)
		request(admin, "GET", asset, nil, 200, nil)
	}
	request(student, "GET", "/student-brand.css", nil, 200, nil)
	request(admin, "GET", "/admin-brand.css", nil, 200, nil)
	request(student, "GET", "/admin-brand.css", nil, 404, nil)
	request(admin, "GET", "/student-brand.css", nil, 404, nil)
	request(student,"GET","/admin.js",nil,404,nil)
	request(admin,"GET","/student.js",nil,404,nil)
	request(admin,"GET","/api/admin/results",nil,401,nil)
	const consentEndpoint = "/api/admin/consent"
	request(student, "POST", consentEndpoint, map[string]string{"text": "Без доступа"}, 404, nil)
	request(student,"GET","/api/admin/results",nil,404,nil)
	request(admin,"POST","/api/admin/login",map[string]any{"password":"admin-test-password"},400,nil)
	request(admin,"POST","/api/admin/login",map[string]any{"login":"Тестовый Администратор Ёлкин","password":"wrong-password"},401,nil)
	login := request(admin,"POST","/api/admin/login",map[string]any{"login":"  тестовый администратор елкин ","password":"admin-test-password"},200,nil)
	adminCookie = login.Result().Cookies()[0]
	var setup map[string]any
	request(admin,"GET","/api/admin/setup",nil,200,&setup)
	if setup["admin"] != "Тестовый Администратор Ёлкин" {
		t.Fatalf("admin name: %v", setup["admin"])
	}
	request(admin,"POST","/api/admin/password",map[string]string{"current":"wrong","next":"new-admin-password"},403,nil)
	request(admin,"POST","/api/admin/password",map[string]string{"current":"admin-test-password","next":"123"},400,nil)
	request(admin,"POST","/api/admin/password",map[string]string{"current":"admin-test-password","next":"new-admin-password"},204,nil)
	saved := adminCookie
	adminCookie = nil
	request(admin,"POST","/api/admin/login",map[string]any{"login":"Тестовый Администратор Ёлкин","password":"admin-test-password"},401,nil)
	request(admin,"POST","/api/admin/login",map[string]any{"login":"Тестовый Администратор Ёлкин","password":"new-admin-password"},200,nil)
	adminCookie = saved
	request(admin,"POST","/api/admin/admins",map[string]string{"name":"Петров","password":"secret-pass"},400,nil)
	request(admin,"POST","/api/admin/admins",map[string]string{"name":"Петров Пётр Петрович","password":"123"},400,nil)
	request(admin,"POST","/api/admin/admins",map[string]string{"name":"Петров  Пётр Петрович","password":"secret-pass"},201,nil)
	request(admin,"POST","/api/admin/admins",map[string]string{"name":"петров пётр петрович","password":"other-pass"},409,nil)
	request(student,"GET","/api/admin/admins",nil,404,nil)
	var admins []adminAccount
	request(admin,"GET","/api/admin/admins",nil,200,&admins)
	if len(admins) != 6 || !slices.ContainsFunc(admins, func(x adminAccount) bool {
		return x.Name == "Петров Пётр Петрович" && x.CreatedBy == "Тестовый Администратор Ёлкин"
	}) {
		t.Fatalf("admins: %+v", admins)
	}
	adminCookie = nil
	request(admin,"POST","/api/admin/login",map[string]any{"login":"Петров Пётр Петрович","password":"other-pass"},401,nil)
	petrov := request(admin,"POST","/api/admin/login",map[string]any{"login":"Петров Пётр Петрович","password":"secret-pass"},200,nil).Result().Cookies()[0]
	adminCookie = petrov
	request(admin,"POST","/api/admin/admins/remove",map[string]string{"name":"Петров Пётр Петрович"},400,nil) // himself
	adminCookie = saved
	request(admin,"POST","/api/admin/admins/remove",map[string]string{"name":"Нет Такого Человека"},404,nil)
	request(admin,"POST","/api/admin/admins/remove",map[string]string{"name":"петров пётр петрович"},204,nil)
	adminCookie = petrov
	request(admin,"GET","/api/admin/setup",nil,401,nil) // his open session ends at once
	request(admin,"POST","/api/admin/login",map[string]any{"login":"Петров Пётр Петрович","password":"secret-pass"},401,nil)
	adminCookie = saved
	request(admin,"POST","/api/admin/admins/remove",map[string]string{"name":"Цурихин Дмитрий Сергеевич"},204,nil)
	if err := a.migrate(ctx); err != nil { // restart: built-in accounts stay removed
		t.Fatal(err)
	}
	request(admin,"GET","/api/admin/admins",nil,200,&admins)
	if len(admins) != 4 || slices.ContainsFunc(admins, func(x adminAccount) bool { return strings.HasPrefix(x.Name, "Цурихин") }) {
		t.Fatalf("after removal: %+v", admins)
	}
	request(admin,"POST","/api/admin/admins",map[string]string{"name":"Петров Пётр Петрович","password":"new-secret"},201,nil)
	adminCookie = nil
	request(admin,"POST","/api/admin/login",map[string]any{"login":"Петров Пётр Петрович","password":"secret-pass"},401,nil)
	request(admin,"POST","/api/admin/login",map[string]any{"login":"Петров Пётр Петрович","password":"new-secret"},200,nil)
	adminCookie = saved
	// The last administrator cannot be removed.
	for _, name := range []string{"Лукьянчиков Егор Игоревич", "Пышненко Кирилл Валерьевич", "Ибатуллин Богдан Альбертович", "Петров Пётр Петрович"} {
		request(admin,"POST","/api/admin/admins/remove",map[string]string{"name":name},204,nil)
	}
	if _, err := db.Exec("UPDATE quiz_admins SET removed_at=clock_timestamp() WHERE login <> $1", adminLogin("Тестовый Администратор Ёлкин")); err != nil {
		t.Fatal(err)
	}
	request(admin,"POST","/api/admin/admins/remove",map[string]string{"name":"Тестовый Администратор Ёлкин"},400,nil)
	group := "CI "+strconv.FormatInt(time.Now().UnixNano(),10)
	request(admin,"POST","/api/admin/groups",map[string]any{"code":group},200,nil)
	const endpoint = "/api/admin/assignments"
	programs := []programGroup{
		{Direction: "Программирование станков с ЧПУ", Number: "26-9"},
		{Direction: "Программирование станков с ЧПУ", Number: "26-10"},
		{Direction: "Промышленная робототехника", Number: "26-1"},
	}
	request(admin, "POST", "/api/admin/assignments", map[string]any{"groups": []string{group}, "test": "missing", "minutes": 2}, 400, nil)
	batch := map[string]any{"groups": []string{group, group}, "programs": programs, "minutes": 2}
	request(admin, "POST", consentEndpoint, map[string]string{"text": "Изменение из админки"}, 404, nil)
	var opened bulkAssignmentResult
	request(admin, "POST", endpoint, batch, 201, &opened)
	if len(opened.Opened) != 4 || len(opened.AlreadyOpen) != 0 || opened.Opened[group] == 0 {
		t.Fatalf("bulk assignment: %+v", opened)
	}
	for _, program := range programs {
		var tests []assignment
		request(student, "GET", "/api/student/tests?"+url.Values{"group": {program.code()}}.Encode(), nil, 200, &tests)
		if len(tests) != 1 || tests[0].ID != opened.Opened[program.code()] || tests[0].Title != chosen.Title || tests[0].Questions != len(chosen.Questions) {
			t.Fatalf("tests for %s: %+v", program.code(), tests)
		}
	}
	var retry bulkAssignmentResult
	request(admin, "POST", endpoint, batch, 201, &retry)
	if len(retry.Opened) != 0 || len(retry.AlreadyOpen) != 4 {
		t.Fatalf("repeat bulk assignment: %+v", retry)
	}
	request(admin, "POST", endpoint, map[string]any{"programs": []programGroup{
		{Direction: programs[0].Direction, Number: "26-0"},
	}, "minutes": 2}, 400, nil)

	id := opened.Opened[group]
	token, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	req := attemptAction{Operation:"start",Token:token,Assignment:id,Group:group,Name:"Иванов Иван", Rules:true}
	const studentAttempt = "/api/student/attempt"
	var view attemptView
	request(student,"POST",studentAttempt,req,400,nil)
	newConsent := consentText()
	if !strings.Contains(newConsent, "152-ФЗ") || !strings.Contains(newConsent, "Алабуга") {
		t.Fatal("built-in consent text is missing")
	}
	var studentConfig map[string]any
	request(student, "GET", "/api/student/groups", nil, 200, &studentConfig)
	if studentConfig["consent"] != newConsent || studentConfig["version"] != digest(newConsent) {
		t.Fatalf("student consent setting: %+v", studentConfig)
	}
	req.Consent = digest("Устаревший текст согласия")
	request(student, "POST", studentAttempt, req, 412, nil)
	req.Consent = digest(newConsent)
	request(student,"POST",studentAttempt,req,200,&view)
	request(student,"POST",studentAttempt,req,200,&view)
	if view.Position != 1 || view.Total != len(chosen.Questions) || len(view.Choices) < 2 {
		t.Fatalf("unexpected initial question: %+v",view)
	}
	var recordedConsent string
	if err := db.QueryRow("SELECT consent_text FROM quiz_live WHERE session_id=$1", digest(token)).Scan(&recordedConsent); err != nil {
		t.Fatal(err)
	}
	if recordedConsent != newConsent {
		t.Fatal("attempt did not store the accepted consent version")
	}
	request(admin,"GET","/api/admin/live",nil,404,nil)
	var bank []byte
	if err := db.QueryRow("SELECT question_set FROM quiz_live WHERE session_id=$1", digest(token)).Scan(&bank); err != nil {
		t.Fatal(err)
	}
	var questions []question
	if err := json.Unmarshal(bank, &questions); err != nil {
		t.Fatal(err)
	}
	req.Operation, req.Position, req.Choice = "answer", 1, nil
	request(student, "POST", studentAttempt, req, 400, nil)
	correctChoice := questions[0].Correct
	req.Operation, req.Position, req.Choice = "answer", 1, &correctChoice
	request(student,"POST",studentAttempt,req,200,&view)
	request(student,"POST",studentAttempt,req,200,&view)
	if view.Position != 2 {
		t.Fatalf("answer retry changed position: %+v",view)
	}
	wrongChoice := (questions[1].Correct + 1) % len(questions[1].Choices)
	req.Position, req.Choice = 2, &wrongChoice
	request(student, "POST", studentAttempt, req, 200, &view)
	request(admin,"POST","/api/admin/assignments/"+strconv.FormatInt(id,10)+"/close",map[string]string{},204,nil)
	req.Operation = "status"
	request(student,"POST",studentAttempt,req,200,&view)
	if view.Status != completed || view.Score != 1 {
		t.Fatalf("result after manual close: %+v", view)
	}
	query := "?"+url.Values{"test":{chosen.ID, "archive"}, "status":{completed}, "name":{"Иванов"},
		"group":{group, programs[0].code()}}.Encode()
	var matches struct{ Rows []resultRow }
	request(admin,"GET","/api/admin/results"+query,nil,200,&matches)
	if len(matches.Rows)==0 || matches.Rows[0].Group != group {
		t.Fatalf("filtered results: %+v",matches)
	}
	var none struct{ Rows []resultRow }
	request(admin,"GET","/api/admin/results?"+url.Values{"group":{group}, "status":{flagged}}.Encode(),nil,200,&none)
	if len(none.Rows) != 0 {
		t.Fatalf("combined filters ignored status: %+v", none)
	}
	selectedModule := a.moduleFor(questions[0])
	questionCount := 0
	for _, item := range questions {
		if a.moduleFor(item) == selectedModule {
			questionCount++
		}
	}
	moduleFilter := url.Values{"group": {group}, "module": {selectedModule}}
	modulePath := "/api/admin/results?" + moduleFilter.Encode()
	request(admin, "GET", modulePath, nil, 200, &matches)
	if len(matches.Rows) != 1 || matches.Rows[0].Percent != (100+questionCount/2)/questionCount {
		t.Fatalf("expected a module score for the general test: %+v", matches.Rows)
	}
	var moduleStats resultStats
	request(admin, "GET", modulePath+"&format=stats", nil, 200, &moduleStats)
	if len(moduleStats.Modules) != 1 || moduleStats.Modules[0].Module != selectedModule || moduleStats.Modules[0].Total != questionCount {
		t.Fatalf("statistics for the selected module: %+v", moduleStats.Modules)
	}
	request(admin, "GET", "/api/admin/results?module=unknown", nil, 400, nil)
	moduleStatement := request(admin, "GET", modulePath+"&format=statement", nil, 200, nil)
	if !bytes.HasPrefix(moduleStatement.Body.Bytes(), []byte("PK")) {
		t.Fatal("expected a module statement workbook")
	}
	var tracking []statementRecord
	request(admin, "GET", "/api/admin/statements", nil, 200, &tracking)
	if len(tracking) != 0 {
		t.Fatalf("downloading a worksheet should not create a tracking entry: %+v", tracking)
	}
	var details struct {
		Answers []struct {
			Number   int
			Module   string
			Selected string
			Expected string
			Correct  bool
		}
		Modules []moduleScore
	}
	request(admin,"GET","/api/admin/answers/"+digest(token),nil,200,&details)
	if len(details.Answers) != view.Total || len(details.Modules) != len(a.modules) {
		t.Fatalf("stored answer count: %d, modules %+v", len(details.Answers), details.Modules)
	}
	for k, item := range details.Answers {
		if item.Number != k+1 {
			t.Fatalf("answer at index %d has number %d", k, item.Number)
		}
		if item.Module == "" || item.Module != a.moduleFor(questions[item.Number-1]) {
			t.Fatalf("answer %d has module %q", item.Number, item.Module)
		}
	}
	correctTotal, wrongTotal := 0, 0
	for _, m := range details.Modules {
		correctTotal += m.Correct
		wrongTotal += m.Wrong
	}
	if correctTotal != 1 || wrongTotal != 1 {
		t.Fatalf("module scores: %+v", details.Modules)
	}
	right, wrong, empty := details.Answers[0], details.Answers[1], details.Answers[2]
	if !right.Correct || right.Selected == "" || right.Selected != right.Expected ||
		wrong.Correct || wrong.Selected == "" || wrong.Selected == wrong.Expected ||
		empty.Correct || empty.Selected != "" || empty.Expected == "" {
		t.Fatalf("stored answers: correct=%+v, incorrect=%+v, unanswered=%+v", right, wrong, empty)
	}
	export := request(admin,"GET","/api/admin/results"+query+"&format=xlsx",nil,200,nil)
	book, err := zip.NewReader(bytes.NewReader(export.Body.Bytes()), int64(export.Body.Len()))
	if err != nil {
		t.Fatal("xlsx is not a ZIP:", err)
	}
	var answerSheet, matrixSheet, styles, workbookXML []byte
	for _, f := range book.File {
		if f.Name == "xl/worksheets/sheet4.xml" || f.Name == "xl/worksheets/sheet5.xml" || f.Name == "xl/styles.xml" || f.Name == "xl/workbook.xml" {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(r)
			r.Close()
			if err != nil {
				t.Fatal(err)
			}
			switch f.Name {
			case "xl/styles.xml":
				styles = data
			case "xl/workbook.xml":
				workbookXML = data
			case "xl/worksheets/sheet4.xml":
				matrixSheet = data
			default:
				answerSheet = data
			}
		}
	}
	for _, want := range []string{
		a.modules[0], "Правильно", "Неправильно", "Без ответа",
		`<mergeCell ref="A1:F1"/>`, `<mergeCell ref="A2:B2"/>`, `<mergeCell ref="C2:D2"/>`, `s="1"`,
		`<pageSetUpPr fitToPage="1"/>`,
		`<pageSetup paperSize="9" orientation="landscape" fitToWidth="1" fitToHeight="2"/>`,
	} {
		if !bytes.Contains(answerSheet, []byte(want)) {
			t.Fatalf("answer sheet lacks %q", want)
		}
	}
	var answerGrid struct {
		Rows []struct {
			Cells []struct {
				Text   string `xml:"is>t"`
				Number int    `xml:"v"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(answerSheet, &answerGrid); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(workbookXML, []byte(`name="Ответы по порядку"`)) {
		t.Fatal("workbook lacks the shared answers sheet")
	}
	if !bytes.Contains(workbookXML, []byte(`name="_xlnm.Print_Area" localSheetId="4"`)) ||
		!bytes.Contains(workbookXML, []byte(fmt.Sprintf("$A$1:$F$%d", len(questions)+4))) {
		t.Fatal("expected a print area covering the full attempt")
	}
	const detailsStart = 4
	if len(answerGrid.Rows) != detailsStart+len(questions) || len(answerGrid.Rows[0].Cells) != 1 ||
		answerGrid.Rows[0].Cells[0].Text != "Иванов Иван" {
		t.Fatalf("expected the student name at the top and %d answers below", len(questions))
	}
	if !strings.Contains(answerGrid.Rows[1].Cells[0].Text, group) || answerGrid.Rows[2].Cells[0].Text != "Результат: 2%" || answerGrid.Rows[3].Cells[1].Text != "Вопрос" {
		t.Fatal("expected the group and the table headings above the answers")
	}
	for i, answer := range details.Answers {
		cells := answerGrid.Rows[detailsStart+i].Cells
		if len(cells) != 6 || cells[0].Number != i+1 || cells[1].Text != questions[i].Text ||
			cells[2].Text != answer.Module || cells[3].Text != answer.Selected || cells[4].Text != answer.Expected {
			t.Fatalf("answer %d is in the wrong row or columns", i+1)
		}
	}
	matrixGrid := answerGrid
	matrixGrid.Rows = nil
	if err := xml.Unmarshal(matrixSheet, &matrixGrid); err != nil {
		t.Fatal(err)
	}
	if len(matrixGrid.Rows) != 2 || len(matrixGrid.Rows[0].Cells) != len(chosen.Questions)+1 ||
		len(matrixGrid.Rows[1].Cells) != len(chosen.Questions)+1 ||
		matrixGrid.Rows[0].Cells[0].Text != "ФИО" || matrixGrid.Rows[1].Cells[0].Text != "Иванов Иван" {
		t.Fatal("expected one matrix row for the student and one column per question")
	}
	selectedByQuestion := map[answerQuestion]string{}
	for i, stored := range questions {
		selectedByQuestion[answerQuestionKey(a.moduleFor(stored), stored)] = details.Answers[i].Selected
	}
	for i, canonical := range chosen.Questions {
		module := a.moduleFor(canonical)
		heading := fmt.Sprintf("%d) %s (%s)", i+1, canonical.Text, module)
		selection := selectedByQuestion[answerQuestionKey(module, canonical)]
		want := slices.Index(canonical.Choices, selection) + 1
		if matrixGrid.Rows[0].Cells[i+1].Text != heading || matrixGrid.Rows[1].Cells[i+1].Number != want {
			t.Fatalf("matrix column %d has a mismatched question or option number", i+1)
		}
	}
	if !bytes.Contains(styles, []byte(`<cellXfs count="6">`)) {
		t.Fatal("answer workbook lacks cell styles")
	}
	var stillOpen []assignment
	request(student, "GET", "/api/student/tests?"+url.Values{"group": {programs[0].code()}}.Encode(), nil, 200, &stillOpen)
	if len(stillOpen) != 1 {
		t.Fatal("closing one group must leave the other group open")
	}
	var reopened bulkAssignmentResult
	request(admin, "POST", endpoint, map[string]any{"groups": []string{group}, "minutes": 2}, 201, &reopened)
	id = reopened.Opened[group]
	if id == 0 {
		t.Fatal("group did not reopen")
	}
	newID := strconv.FormatInt(id,10)
	if _, err := db.Exec("UPDATE quiz_assignments SET opened_at=clock_timestamp()-interval '3 minutes',closes_at=clock_timestamp()-interval '1 minute' WHERE id=$1",id); err != nil {
		t.Fatal(err)
	}
	if err := a.expire(ctx); err != nil {
		t.Fatal(err)
	}
	var ended bool
	if err := db.QueryRow("SELECT closed_at=closes_at FROM quiz_assignments WHERE id=$1",id).Scan(&ended); err != nil || !ended {
		t.Fatalf("auto close %s: %t %v",newID,ended,err)
	}
	if _, err := db.Exec("INSERT INTO quiz_live(session_id,name,group_code,updated_at) VALUES ($1,'legacy',$2,now()-interval '2 days')",group,group); err != nil {
		t.Fatal(err)
	}
	if err := a.cleanup(ctx,false); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM quiz_live WHERE session_id=$1",group).Scan(&count); err != nil || count!=1 {
		t.Fatalf("preview modified data: %d %v",count,err)
	}
	if err := a.cleanup(ctx,true); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM quiz_live WHERE session_id=$1",group).Scan(&count); err != nil || count!=0 {
		t.Fatalf("cleanup did not delete legacy row: %d %v",count,err)
	}
	request(admin,"GET","/api/admin/answers/"+digest(token),nil,200,nil)

	// Leaving the page during an attempt counts as cheating and zeroes the result.
	cheatGroup := programs[1].code()
	cheatToken, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	cheat := attemptAction{Operation:"start", Token:cheatToken, Assignment:opened.Opened[cheatGroup], Group:cheatGroup,
		Name:"Петров Пётр", Rules:true, Consent:digest(newConsent)}
	request(student, "POST", studentAttempt, cheat, 200, &view)
	if err := db.QueryRow("SELECT question_set FROM quiz_live WHERE session_id=$1", digest(cheatToken)).Scan(&bank); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(bank, &questions); err != nil {
		t.Fatal(err)
	}
	cheatRight := questions[0].Correct
	cheat.Operation, cheat.Position, cheat.Choice = "answer", 1, &cheatRight
	request(student, "POST", studentAttempt, cheat, 200, &view)
	cheat.Operation, cheat.Reason = "flag", "screenshot"
	request(student, "POST", studentAttempt, cheat, 200, &view)
	if view.Status != flagged || view.Score != 0 {
		t.Fatalf("cheating attempt: %+v", view)
	}
	var cheated struct{ Rows []resultRow }
	request(admin, "GET", "/api/admin/results?"+url.Values{"group":{cheatGroup}, "status":{flagged}}.Encode(), nil, 200, &cheated)
	if len(cheated.Rows) != 1 || cheated.Rows[0].Percent != 0 || cheated.Rows[0].Reason != "Снимок экрана" {
		t.Fatalf("cheating result: %+v", cheated)
	}
	var summary resultStats
	request(admin, "GET", "/api/admin/results?"+url.Values{"group":{cheatGroup}, "format":{"stats"}}.Encode(), nil, 200, &summary)
	if summary.Total.Attempts != 1 || summary.Total.Cheating != 1 || summary.Total.Average != 0 || len(summary.Groups) != 1 ||
		len(summary.Modules) != 4 || len(summary.Questions) != 0 {
		t.Fatalf("stats: %+v", summary)
	}
	var mainStats resultStats
	request(admin, "GET", "/api/admin/results?"+url.Values{"group":{group}, "format":{"stats"}}.Encode(), nil, 200, &mainStats)
	if len(mainStats.Questions) == 0 || mainStats.Questions[0].Wrong < 1 || mainStats.Questions[0].Module == "" ||
		mainStats.Questions[0].CommonWrong == "" {
		t.Fatalf("question stats: %+v", mainStats.Questions)
	}
	for _, format := range []string{"xlsx", "statsxlsx", "statement"} {
		params := url.Values{"group": {group, cheatGroup}, "format": {format}}
		exported := request(admin, "GET", "/api/admin/results?"+params.Encode(), nil, 200, nil)
		book, err := zip.NewReader(bytes.NewReader(exported.Body.Bytes()), int64(exported.Body.Len()))
		if err != nil {
			t.Fatal(err)
		}
		want := "Иванов Иван"
		if format == "statsxlsx" {
			want = group
		}
		foundCompleted := false
		for _, f := range book.File {
			if !strings.HasPrefix(f.Name, "xl/worksheets/sheet") {
				continue
			}
			reader, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			contents, err := io.ReadAll(reader)
			reader.Close()
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(contents, []byte(cheatGroup)) || bytes.Contains(contents, []byte("Петров Пётр")) ||
				bytes.Contains(contents, []byte(flagged)) {
				t.Fatalf("flagged attempt exported in %s (%s)", f.Name, format)
			}
			foundCompleted = foundCompleted || bytes.Contains(contents, []byte(want))
		}
		if !foundCompleted {
			t.Fatalf("completed attempt missing from %s export", format)
		}
	}
	request(admin, "GET", "/api/admin/results?"+url.Values{"group": {cheatGroup}, "format": {"statement"}}.Encode(), nil, 404, nil)
	// A flagged result and its answers remain visible when the same learner starts again.
	newTokenValue, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	retryAttempt := cheat
	retryAttempt.Operation, retryAttempt.Token, retryAttempt.Name = "start", newTokenValue, "  пЕТРОВ  пЁТР  "
	request(student, "POST", studentAttempt, retryAttempt, 200, &view)
	if view.Status != inProgress || view.Position != 1 {
		t.Fatalf("retry after a violation did not start at question one: %+v", view)
	}
	var savedName string
	if err := db.QueryRow("SELECT name FROM quiz_live WHERE session_id=$1", digest(newTokenValue)).Scan(&savedName); err != nil || savedName != "Петров Пётр" {
		t.Fatalf("normalized name %q: %v", savedName, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM quiz_answers WHERE session_id=$1", digest(cheatToken)).Scan(&count); err != nil || count != 1 {
		t.Fatalf("previous attempt answers: %d, %v", count, err)
	}
	duplicateToken, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	retryAttempt.Token = duplicateToken
	request(student, "POST", studentAttempt, retryAttempt, 409, nil)

	const ownDirection = "Производственные проекты"
	var savedDirection direction
	request(admin, "POST", "/api/admin/directions", map[string]string{"name": ownDirection}, 200, &savedDirection)
	if savedDirection.Name != ownDirection || savedDirection.Code != ownDirection {
		t.Fatalf("saved direction: %+v", savedDirection)
	}
	customPayload := map[string]any{"title": "Механика роботов", "questions": []map[string]any{
		{"text": "Сколько осей?", "choices": []string{"Шесть", "Три"}, "correct": 0},
	}}
	var custom testOption
	request(admin, "POST", "/api/admin/tests", customPayload, 201, &custom)
	var customSetup struct {
		Directions []direction
		Tests []testOption
	}
	request(admin, "GET", "/api/admin/setup", nil, 200, &customSetup)
	if !slices.Contains(customSetup.Directions, savedDirection) || !slices.Contains(customSetup.Tests, custom) || custom.Questions != 1 {
		t.Fatalf("custom direction/test missing from setup: %+v", customSetup)
	}
	var assigned bulkAssignmentResult
	request(admin, "POST", endpoint, map[string]any{"programs": []programGroup{{Direction: ownDirection, Number: "26-2"}},
		"test": custom.ID, "minutes": 2}, 201, &assigned)
	ownGroup := ownDirection + "-26-2"
	ownAssignmentID := assigned.Opened[ownGroup]
	var ownTests []assignment
	request(student, "GET", "/api/student/tests?"+url.Values{"group": {ownGroup}}.Encode(), nil, 200, &ownTests)
	if len(ownTests) != 1 || ownTests[0].ID != ownAssignmentID || ownTests[0].Title != custom.Title || ownTests[0].Questions != 1 {
		t.Fatalf("test not available to the custom group: %+v", ownTests)
	}
	customToken, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	customAttempt := attemptAction{Operation: "start", Token: customToken, Assignment: ownAssignmentID, Group: ownGroup,
		Name: "Проверочный Колледжист", Consent: digest(newConsent), Rules: true}
	request(student, "POST", studentAttempt, customAttempt, 200, &view)
	choice := slices.Index(view.Choices, "Шесть")
	if view.Total != 1 || choice < 0 {
		t.Fatalf("wrong test bank: %+v", view)
	}
	customAttempt.Operation, customAttempt.Position, customAttempt.Choice = "answer", 1, &choice
	request(student, "POST", studentAttempt, customAttempt, 200, &view)
	if view.Status != completed || view.Score != 1 {
		t.Fatalf("custom answer not graded: %+v", view)
	}

	// Attempts with the same student name remain separate blocks on one sheet.
	multiExport, err := a.exportResults(ctx, []resultRow{
		{ID: digest(token), Name: "Иванов Иван", Group: group},
		{ID: digest(customToken), Name: "Иванов Иван", Group: ownGroup, testID: custom.ID},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	multiBook, err := zip.NewReader(bytes.NewReader(multiExport), int64(len(multiExport)))
	if err != nil {
		t.Fatal(err)
	}
	answersFile, err := multiBook.Open("xl/worksheets/sheet5.xml")
	if err != nil {
		t.Fatal(err)
	}
	multiAnswersXML, err := io.ReadAll(answersFile)
	answersFile.Close()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(multiAnswersXML, []byte("Иванов Иван")) != 2 {
		t.Fatal("expected both attempts on the same worksheet, each headed by a name")
	}
	manifest, err := multiBook.Open("xl/workbook.xml")
	if err != nil {
		t.Fatal(err)
	}
	manifestXML, err := io.ReadAll(manifest)
	manifest.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(manifestXML, []byte("$A$1:$F$54,")) || !bytes.Contains(manifestXML, []byte("$A$56:$F$60")) {
		t.Fatal("expected individual print areas for both attempts")
	}


	resultPath := "/api/admin/results?"
	scoreFilter := url.Values{"group": {ownGroup}, "scoreMin": {"90"}, "sort": {"scoreDesc"}}
	request(admin, "GET", resultPath+scoreFilter.Encode(), nil, 200, &matches)
	if len(matches.Rows) != 1 || matches.Rows[0].Percent != 100 {
		t.Fatalf("score filter omitted 100%%: %+v", matches.Rows)
	}
	scoreFilter.Set("scoreMax", "99")
	request(admin, "GET", resultPath+scoreFilter.Encode(), nil, 200, &matches)
	if len(matches.Rows) != 0 {
		t.Fatalf("score filter ignored maximum: %+v", matches.Rows)
	}
	scoreFilter.Set("scoreMax", "89")
	request(admin, "GET", resultPath+scoreFilter.Encode(), nil, 400, nil)

	// Generating a workbook creates a record that can be signed and given an attached scan.
	trackerPath := "/api/admin/statements"
	exported := request(admin, "POST", trackerPath+"?"+url.Values{"group": {ownGroup}}.Encode(), map[string]any{}, 200, nil)
	if !bytes.HasPrefix(exported.Body.Bytes(), []byte("PK")) {
		t.Fatal("expected the exported workbook")
	}
	var records []statementRecord
	request(admin, "GET", trackerPath, nil, 200, &records)
	if len(records) != 1 || len(records[0].Groups) != 1 || records[0].Groups[0] != ownGroup ||
		records[0].Exported.IsZero() || records[0].Signed != nil || records[0].Uploaded != nil {
		t.Fatalf("unexpected export record: %+v", records)
	}
	recordPath := trackerPath + "/" + strconv.FormatInt(records[0].ID, 10)
	pdf := []byte("%PDF-1.4\nSample test upload")
	sendFile := func(want int) {
		r := httptest.NewRequest("POST", recordPath+"/file", bytes.NewReader(pdf))
		r.Header.Set("Content-Type", "application/octet-stream")
		r.AddCookie(adminCookie)
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("file upload status %d, expected %d: %s", w.Code, want, w.Body.String())
		}
	}
	sendFile(409)
	request(admin, "POST", recordPath+"/sign", map[string]any{}, 204, nil)
	sendFile(204)
	request(admin, "GET", trackerPath, nil, 200, &records)
	if records[0].Signed == nil || records[0].Uploaded == nil {
		t.Fatalf("missing status dates: %+v", records[0])
	}
	scan := request(admin, "GET", recordPath+"/file", nil, 200, nil)
	if !bytes.Equal(scan.Body.Bytes(), pdf) || scan.Header().Get("Content-Type") != "application/pdf" {
		t.Fatal("signed scan was not returned")
	}

	renamedGroup := "Проекты ОПП-26-3"
	request(admin, "POST", "/api/admin/groups/rename",
		map[string]any{"code": ownGroup, "direction": "Проекты ОПП", "number": "26-3"}, 200, nil)
	request(student, "GET", "/api/student/tests?"+url.Values{"group": {renamedGroup}}.Encode(), nil, 200, &ownTests)
	if len(ownTests) != 1 || ownTests[0].ID != ownAssignmentID {
		t.Fatalf("renaming lost the assignment: %+v", ownTests)
	}
	var renamedRows struct{ Rows []resultRow }
	request(admin, "GET", "/api/admin/results?"+url.Values{"group": {renamedGroup}}.Encode(), nil, 200, &renamedRows)
	if len(renamedRows.Rows) != 1 || renamedRows.Rows[0].Group != renamedGroup || renamedRows.Rows[0].Percent != 100 {
		t.Fatalf("renaming lost the result: %+v", renamedRows.Rows)
	}
	request(admin, "GET", trackerPath, nil, 200, &records)
	if records[0].Groups[0] != ownGroup {
		t.Fatalf("historical workbook group was changed: %+v", records[0].Groups)
	}

	const testsPath = "/api/admin/tests"
	const directionsPath = "/api/admin/directions"
	template := request(admin, "GET", testsPath+"/template?format=csv", nil, 200, nil)
	if !bytes.HasPrefix(template.Body.Bytes(), []byte("\xEF\xBB\xBF")) {
		t.Fatal("missing UTF-8 BOM in the Excel template")
	}
	importCSV := func(data []byte, want int, saved *testOption) {
		r := httptest.NewRequest("POST", testsPath+"/import", bytes.NewReader(data))
		r.Header.Set("Content-Type", "text/csv")
		r.AddCookie(adminCookie)
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("CSV import status %d, expected %d: %s", w.Code, want, w.Body.String())
		}
		if saved != nil {
			if err := json.Unmarshal(w.Body.Bytes(), saved); err != nil {
				t.Fatal(err)
			}
		}
	}
	var imported testOption
	inputCSV := template.Body.String() + "Тест из Excel;Сколько осей?;Шесть;Три;;;;;;;1\r\n"
	importCSV([]byte(inputCSV), 201, &imported)
	if imported.Questions != 1 || imported.Title != "Тест из Excel" {
		t.Fatalf("bad imported test: %+v", imported)
	}
	importCSV([]byte(strings.Replace(inputCSV, ";1\r\n", ";9\r\n", 1)), 400, nil)
	importedCSV := request(admin, "GET", testsPath+"/"+imported.ID+"/export?format=csv", nil, 200, nil)
	var roundTrip testOption
	importCSV(importedCSV.Body.Bytes(), 201, &roundTrip)
	if roundTrip.ID != imported.ID {
		t.Fatal("reimporting the exported test should return the same test")
	}
	request(admin, "POST", testsPath+"/"+custom.ID+"/rename", map[string]string{"title": imported.Title}, 409, nil)
	request(admin, "POST", testsPath+"/"+custom.ID+"/rename", map[string]string{"title": "Механика и роботы"}, 200, nil)
	request(admin, "POST", testsPath+"/"+custom.ID+"/remove", map[string]string{}, 204, nil)
	request(admin, "GET", testsPath+"/"+custom.ID+"/export", nil, 404, nil)
	request(admin, "POST", endpoint, map[string]any{"groups": []string{group}, "test": custom.ID, "minutes": 2}, 404, nil)
	request(student, "GET", "/api/student/tests?"+url.Values{"group": {renamedGroup}}.Encode(), nil, 200, &ownTests)
	if len(ownTests) != 1 || ownTests[0].ID != ownAssignmentID {
		t.Fatal("deleting the original test removed an existing assignment")
	}
	request(admin, "GET", "/api/admin/results?"+url.Values{"group": {renamedGroup}, "format": {"xlsx"}}.Encode(), nil, 200, nil)

	const changedDirection = "Проектирование производств"
	var renamedDirection direction
	request(admin, "POST", directionsPath+"/rename",
		map[string]string{"name": changedDirection, "code": savedDirection.Code}, 200, &renamedDirection)
	if renamedDirection.Code != savedDirection.Code || renamedDirection.Name != changedDirection {
		t.Fatal("renaming a direction changed its group prefix")
	}
	request(admin, "POST", directionsPath+"/remove", map[string]string{"code": savedDirection.Code}, 204, nil)
	request(admin, "POST", endpoint, map[string]any{"programs": []programGroup{
		{Direction: savedDirection.Code, Number: "26-9"},
	}, "minutes": 2}, 400, nil)
	request(admin, "GET", "/api/admin/setup", nil, 200, &customSetup)
	for _, entry := range customSetup.Tests {
		if entry.ID == custom.ID {
			t.Fatal("removed test still listed")
		}
	}
	for _, entry := range customSetup.Directions {
		if entry.Code == savedDirection.Code {
			t.Fatal("removed direction still listed")
		}
	}

	const excelTemplate = "/api/admin/tests/template"
	xlsxTemplate := request(admin, "GET", excelTemplate, nil, 200, nil)
	templateRows, err := readTestWorksheet(xlsxTemplate.Body.Bytes())
	if err != nil || len(templateRows) != 1 || templateRows[0].cells[0] != "Вопрос" ||
		templateRows[0].cells[1] != "Правильный ответ" || templateRows[0].cells[2] != "Ответы:" {
		t.Fatalf("Excel template: %+v, %v", templateRows, err)
	}
	sheet := sheetData{name: "Тест", rows: [][]any{
		{"Вопрос", "Правильный ответ", "Ответы:"},
		{"Выберите значения", "2, 3, 5", 5, 4, 2, 3, 1, 0, 3, 3, 2, 4},
	}}
	testFile, err := workbook([]sheetData{sheet})
	if err != nil {
		t.Fatal(err)
	}
	uploadXLSX := func(data []byte) testOption {
		params := url.Values{"title": {"Тест по шаблону Excel"}}
		r := httptest.NewRequest("POST", testsPath+"/import?"+params.Encode(), bytes.NewReader(data))
		r.Header.Set("Content-Type", testXLSXType)
		r.AddCookie(adminCookie)
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, r)
		if w.Code != 201 {
			t.Fatalf("Excel import status %d: %s", w.Code, w.Body.String())
		}
		var saved testOption
		if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil {
			t.Fatal(err)
		}
		return saved
	}
	excelTest := uploadXLSX(testFile)
	exportedTest := request(admin, "GET", testsPath+"/"+excelTest.ID+"/export", nil, 200, nil)
	if uploadXLSX(exportedTest.Body.Bytes()).ID != excelTest.ID {
		t.Fatal("Excel round trip did not preserve the test")
	}
	const testGroup = "ГРУППА EXCEL"
	request(admin, "POST", "/api/admin/groups", map[string]string{"code": testGroup}, 200, nil)
	var excelAssignment bulkAssignmentResult
	request(admin, "POST", endpoint, map[string]any{"groups": []string{testGroup}, "test": excelTest.ID, "minutes": 2}, 201, &excelAssignment)
	tryMulti := func(name string, all bool) {
		token, err := newToken()
		if err != nil {
			t.Fatal(err)
		}
		action := attemptAction{Operation: "start", Token: token, Assignment: excelAssignment.Opened[testGroup],
			Group: testGroup, Name: name, Rules: true, Consent: digest(newConsent)}
		request(student, "POST", studentAttempt, action, 200, &view)
		if !view.Multiple || len(view.Choices) != 6 {
			t.Fatalf("multiple-choice question: %+v", view)
		}
		for i, value := range view.Choices {
			if value == "2" || (all && (value == "3" || value == "5")) {
				action.Choices = append(action.Choices, i)
			}
		}
		action.Operation, action.Position = "answer", 1
		request(student, "POST", studentAttempt, action, 200, &view)
		if view.Status != completed || (view.Score == 1) != all {
			t.Fatalf("multiple-choice score: %+v", view)
		}
	}
	tryMulti("Студент Первый", true)
	tryMulti("Студент Второй", false)
	request(admin, "GET", "/api/admin/results?"+url.Values{"group": {testGroup}, "format": {"xlsx"}}.Encode(), nil, 200, nil)

}
