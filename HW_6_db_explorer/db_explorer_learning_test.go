package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// Запуск из HW_6/db без MySQL:
// go test -v db_explorer.go db_explorer_learning_test.go

// 1. Сначала угадай, какое значение получит value и чему равен ok.
func TestLearnJSON(t *testing.T) {
	var body map[string]any
	if err := json.Unmarshal([]byte(`{"points":7,"updated":null}`), &body); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"points", "updated", "title"} {
		value, ok := body[key]
		t.Logf("%s -> value=%v, тип=%T, ok=%t", key, value, value, ok)
	}
	if body["points"] != float64(7) {
		t.Error("Число из JSON должно стать float64")
	}
	if value, ok := body["updated"]; !ok || value != nil {
		t.Error("У переданного null должны быть value=nil и ok=true")
	}
	if _, ok := body["title"]; ok {
		t.Error("У пропущенного ключа должно быть ok=false")
	}
}

// 2. Проверь, что меняется при другом типе колонки или при Nullable=true.
func TestLearnTypes(t *testing.T) {
	cases := []struct {
		sqlType  string
		nullable bool
		input    string // JSON, поэтому 7 и "7" различаются
		want     bool
	}{
		{"int(11)", false, "7", true},
		{"int(11)", false, "7.5", false},
		{"int unsigned", false, `"7"`, false},
		{"double", false, "7.5", true},
		{"varchar(255)", false, `"7"`, true},
		{"varchar(255)", false, "7", false},
		{"text", false, "null", false},
		{"text", true, "null", true},
	}
	for _, tc := range cases {
		col := ColumnInfo{Type: tc.sqlType, Nullable: tc.nullable}
		var value any
		if err := json.Unmarshal([]byte(tc.input), &value); err != nil {
			t.Fatal(err)
		}
		got := col.validValue(value)
		t.Logf("%s, nullable=%t, JSON=%s -> тип Go %T, допустимо=%t",
			tc.sqlType, tc.nullable, tc.input, value, got)
		if got != tc.want {
			t.Errorf("%s, JSON=%s: получили %t, ожидали %t", tc.sqlType, tc.input, got, tc.want)
		}
	}
}

// 3. Сравни один и тот же JSON для PUT и POST. В выводе видны SQL и аргументы.
func TestLearnHTTP(t *testing.T) {
	items := TableInfo{
		Name: "items", PrimaryKey: "id",
		Columns: []ColumnInfo{
			{Name: "id", Type: "int", AutoIncrement: true},
			{Name: "title", Type: "varchar(255)"},
			{Name: "description", Type: "text"},
			{Name: "updated", Type: "varchar(255)", Nullable: true},
		},
	}
	cases := []struct {
		name, method, path, body string
		status                   int
		response                 string
		query                    string // Пустая строка означает, что Exec вызываться не должен.
		args                     []any
	}{
		{
			"create", "PUT", "/items/", `{"title":"Go"}`,
			200, `{"response":{"id":3}}`,
			"INSERT INTO `items` (`title`, `description`, `updated`) VALUES (?, ?, ?)",
			[]any{"Go", "", nil},
		},
		{
			"update", "POST", "/items/3", `{"title":"Go"}`,
			200, `{"response":{"updated":1}}`,
			"UPDATE `items` SET `title` = ? WHERE `id` = ?",
			[]any{"Go", "3"},
		},
		{
			"ignore_id_and_extra", "PUT", "/items/", `{"id":42,"title":"O'Reilly","extra":5}`,
			200, `{"response":{"id":3}}`,
			"INSERT INTO `items` (`title`, `description`, `updated`) VALUES (?, ?, ?)",
			[]any{"O'Reilly", "", nil},
		},
		{
			"clear_nullable", "POST", "/items/3", `{"updated":null}`,
			200, `{"response":{"updated":1}}`,
			"UPDATE `items` SET `updated` = ? WHERE `id` = ?",
			[]any{nil, "3"},
		},
		{
			"schema_order", "POST", "/items/3", `{"updated":"me","title":"Go"}`,
			200, `{"response":{"updated":1}}`,
			"UPDATE `items` SET `title` = ?, `updated` = ? WHERE `id` = ?",
			[]any{"Go", "me", "3"},
		},
		{
			"reject_id", "POST", "/items/3", `{"id":42}`,
			400, `{"error":"field id have invalid type"}`, "", nil,
		},
		{
			"reject_null", "POST", "/items/3", `{"title":null}`,
			400, `{"error":"field title have invalid type"}`, "", nil,
		},
		{
			"reject_number", "PUT", "/items/", `{"title":7}`,
			400, `{"error":"field title have invalid type"}`, "", nil,
		},
		{
			"unknown_only", "POST", "/items/3", `{"extra":42}`,
			200, `{"response":{"updated":0}}`, "", nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &learningDB{}
			db := sql.OpenDB(rec)
			defer db.Close()
			explorer := DBExplorer{db: db, tables: map[string]TableInfo{"items": items}}

			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			w := httptest.NewRecorder()
			explorer.ServeHTTP(w, req)

			t.Log(tc.method, tc.path, tc.body)
			if rec.calls == 0 {
				t.Log("SQL не выполнялся")
			} else {
				t.Log("SQL:", rec.query)
				t.Logf("args: %#v", rec.args)
			}
			t.Log("HTTP", w.Code, strings.TrimSpace(w.Body.String()))
			if w.Code != tc.status || strings.TrimSpace(w.Body.String()) != tc.response {
				t.Errorf("Ожидали HTTP %d %s", tc.status, tc.response)
			}
			wantCalls := 0
			if tc.query != "" {
				wantCalls = 1
			}
			if rec.calls != wantCalls || rec.query != tc.query || !reflect.DeepEqual(rec.args, tc.args) {
				t.Errorf("Ожидали %d вызовов Exec, SQL=%q, args=%#v", wantCalls, tc.query, tc.args)
			}
		})
	}
}

// Ниже только вспомогательный код. Он перехватывает Exec через database/sql.
// Никакого подключения к MySQL нет. Ответы базы заданы для примера.
type learningDB struct {
	calls int
	query string
	args  []any
}

func (db *learningDB) Connect(context.Context) (driver.Conn, error) { return db, nil }
func (db *learningDB) Driver() driver.Driver                        { return db }
func (db *learningDB) Open(string) (driver.Conn, error)             { return db, nil }
func (db *learningDB) Close() error                                 { return nil }
func (db *learningDB) Prepare(string) (driver.Stmt, error)          { return nil, driver.ErrSkip }
func (db *learningDB) Begin() (driver.Tx, error)                    { return nil, driver.ErrSkip }
func (db *learningDB) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	db.calls++
	db.query = query
	for _, arg := range args {
		db.args = append(db.args, arg.Value)
	}
	return learningResult{}, nil
}

type learningResult struct{}

func (learningResult) LastInsertId() (int64, error) { return 3, nil }
func (learningResult) RowsAffected() (int64, error) { return 1, nil }
