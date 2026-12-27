package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// requestSearchServer вызывает обработчик без запуска реального сетевого сервера.
func requestSearchServer(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	recorder := httptest.NewRecorder()
	SearchServer(recorder, req)
	return recorder
}

func decodeUsers(t *testing.T, recorder *httptest.ResponseRecorder) []User {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("ожидали HTTP 200, получили %d: %s", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type: ожидали application/json, получили %q", got)
	}
	var users []User
	if err := json.Unmarshal(recorder.Body.Bytes(), &users); err != nil {
		t.Fatalf("невалидный JSON: %v; тело: %s", err, recorder.Body.String())
	}
	if users == nil {
		t.Fatalf("ожидали JSON-массив, получили %s", recorder.Body.String())
	}
	return users
}

func userIDs(users []User) []int {
	ids := make([]int, 0, len(users))
	for _, user := range users {
		ids = append(ids, user.ID)
	}
	return ids
}

func TestSearchServerResults(t *testing.T) {
	cases := []struct {
		name, path string
		ids        []int
	}{
		{"поиск по имени", "/search?query=Boyd&limit=5", []int{0}},
		{"поиск по About", "/search?query=Nulla+cillum+enim+voluptate+consequat+laborum&limit=5", []int{0}},
		{"порядок как в XML", "/search?order_by=0&limit=4&offset=1", []int{1, 2, 3, 4}},
		{"Name по умолчанию", "/search?order_by=1&limit=3", []int{15, 16, 19}},
		{"Name убывание", "/search?order_field=Name&order_by=-1&limit=3", []int{13, 33, 18}},
		{"Id возрастание", "/search?order_field=Id&order_by=1&offset=1&limit=3", []int{1, 2, 3}},
		{"Id убывание", "/search?order_field=Id&order_by=-1&limit=3", []int{34, 33, 32}},
		{"пустой результат", "/search?query=this-string-does-not-exist&limit=5", []int{}},
		{"нулевой limit", "/search?limit=0", []int{}},
		{"смещение за конец", "/search?order_by=0&offset=100&limit=5", []int{}},
		{"limit больше остатка", "/search?order_by=0&offset=33&limit=50", []int{33, 34}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			users := decodeUsers(t, requestSearchServer(t, tc.path))
			if got := userIDs(users); !reflect.DeepEqual(got, tc.ids) {
				t.Errorf("ID: получили %v, хотели %v", got, tc.ids)
			}
			if tc.name == "поиск по имени" {
				if len(users) != 1 || users[0].Name != "Boyd Wolf" || users[0].Age != 22 || users[0].Gender != "male" {
					t.Errorf("неверные данные найденного пользователя: %+v", users)
				}
			}
		})
	}
}

func TestSearchServerAgeOrdering(t *testing.T) {
	for _, order := range []int{OrderByAsc, OrderByDesc} {
		t.Run(strconv.Itoa(order), func(t *testing.T) {
			url := fmt.Sprintf("/search?order_field=Age&order_by=%d&limit=35", order)
			users := decodeUsers(t, requestSearchServer(t, url))
			if len(users) != 35 {
				t.Fatalf("ожидали 35 пользователей, получили %d", len(users))
			}
			for i := 1; i < len(users); i++ {
				if (order == OrderByAsc && users[i-1].Age > users[i].Age) ||
					(order == OrderByDesc && users[i-1].Age < users[i].Age) {
					t.Fatalf("неправильная сортировка по возрасту на позициях %d/%d: %d, %d", i-1, i, users[i-1].Age, users[i].Age)
				}
			}
			if order == OrderByAsc && (users[0].Age != 21 || users[len(users)-1].Age != 40) {
				t.Errorf("неверные крайние возрасты: %d и %d", users[0].Age, users[len(users)-1].Age)
			}
			if order == OrderByDesc && (users[0].Age != 40 || users[len(users)-1].Age != 21) {
				t.Errorf("неверные крайние возрасты: %d и %d", users[0].Age, users[len(users)-1].Age)
			}
		})
	}
}

func TestSearchServerInvalidParameters(t *testing.T) {
	cases := []struct {
		name, path, message string
	}{
		{"неверное order_by текст", "/search?order_by=abc", "Invalid order_by"},
		{"неверное order_by число", "/search?order_by=2", "Invalid order_by"},
		{"неверный limit текст", "/search?limit=abc", "Invalid limit"},
		{"отрицательный limit", "/search?limit=-1", "Invalid limit"},
		{"неверный offset текст", "/search?offset=abc", "Invalid offset"},
		{"отрицательный offset", "/search?offset=-1", "Invalid offset"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := requestSearchServer(t, tc.path)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("ожидали 400, получили %d: %s", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), tc.message) {
				t.Errorf("ожидали сообщение %q, получили %q", tc.message, w.Body.String())
			}
		})
	}
}

func TestSearchServerBadOrderFieldJSON(t *testing.T) {
	// Ошибка должна возвращаться даже при order_by=0.
	w := requestSearchServer(t, "/search?order_field=Height&order_by=0")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("ожидали 400, получили %d", w.Code)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("неверный Content-Type %q", got)
	}
	var response SearchErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("невалидный JSON ошибки: %v", err)
	}
	if response.Error != ErrorBadOrderField {
		t.Errorf("неверный Error: %q", response.Error)
	}
}

func withTemporaryDataset(t *testing.T, xmlData []byte) {
	t.Helper()
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if xmlData != nil {
		if err := os.WriteFile(filepath.Join(dir, "dataset.xml"), xmlData, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	// Тесты не запускаются через t.Parallel: chdir меняет каталог всего процесса.
	t.Cleanup(func() {
		if err := os.Chdir(oldDir); err != nil {
			t.Errorf("не удалось восстановить каталог: %v", err)
		}
	})
}

func TestSearchServerFileErrors(t *testing.T) {
	t.Run("файл отсутствует", func(t *testing.T) {
		withTemporaryDataset(t, nil)
		w := requestSearchServer(t, "/search?limit=1")
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Ошибка чтения файла") {
			t.Fatalf("ожидали ошибку чтения с HTTP 500; получили %d: %s", w.Code, w.Body.String())
		}
	})
	t.Run("поврежден XML", func(t *testing.T) {
		withTemporaryDataset(t, []byte("<root><row><id>1</id>"))
		w := requestSearchServer(t, "/search?limit=1")
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Ошибка разбора XML") {
			t.Fatalf("ожидали ошибку XML с HTTP 500; получили %d: %s", w.Code, w.Body.String())
		}
	})
}

func TestFindUsersValidation(t *testing.T) {
	sc := &SearchClient{URL: "http://127.0.0.1:1"}
	for _, tc := range []struct {
		name    string
		req     SearchRequest
		message string
	}{
		{"отрицательный лимит", SearchRequest{Limit: -1}, "limit must be > 0"},
		{"отрицательное смещение", SearchRequest{Limit: 1, Offset: -1}, "offset must be > 0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := sc.FindUsers(tc.req)
			if res != nil || err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("ожидали ошибку %q, получили result=%v err=%v", tc.message, res, err)
			}
		})
	}
}

func TestFindUsersPaginationAndRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/search" {
			t.Errorf("неверный метод или путь: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("AccessToken") != "my-token" {
			t.Errorf("неверный AccessToken: %q", r.Header.Get("AccessToken"))
		}
		q := r.URL.Query()
		for key, want := range map[string]string{
			"limit": "3", "offset": "4", "query": "Boyd", "order_by": "1", "order_field": "Age",
		} {
			if got := q.Get(key); got != want {
				t.Errorf("параметр %s: %q, ожидали %q", key, got, want)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]User{{ID: 0, Name: "Boyd Wolf"}, {ID: 1}, {ID: 2}})
	}))
	defer server.Close()
	sc := &SearchClient{URL: server.URL + "/search", AccessToken: "my-token"}
	got, err := sc.FindUsers(SearchRequest{Limit: 2, Offset: 4, Query: "Boyd", OrderField: "Age", OrderBy: 1})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !got.NextPage || !reflect.DeepEqual(userIDs(got.Users), []int{0, 1}) {
		t.Errorf("ожидали двух пользователей с NextPage=true, получили %+v", got)
	}
}

func TestFindUsersShortPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]User{{ID: 7, Name: "Seven"}})
	}))
	defer server.Close()
	got, err := (&SearchClient{URL: server.URL}).FindUsers(SearchRequest{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got.NextPage || len(got.Users) != 1 || got.Users[0].ID != 7 || got.Users[0].Name != "Seven" {
		t.Errorf("ожидали одного пользователя и NextPage=false, получили %+v", got)
	}
}

func TestFindUsersLimitCappedAt25(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("limit"); got != "26" {
			t.Errorf("ожидали limit=26, получили %q", got)
		}
		values := make([]User, 26)
		for i := range values {
			values[i].ID = i
		}
		_ = json.NewEncoder(w).Encode(values)
	}))
	defer server.Close()
	got, err := (&SearchClient{URL: server.URL}).FindUsers(SearchRequest{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if !got.NextPage || len(got.Users) != 25 || got.Users[0].ID != 0 || got.Users[24].ID != 24 {
		t.Errorf("неверное ограничение 25 пользователей: %+v", got)
	}
}

func TestFindUsersHTTPFailures(t *testing.T) {
	cases := []struct {
		name           string
		status         int
		body, expected string
	}{
		{"нет доступа", 401, ``, "bad AccessToken"},
		{"ошибка сервера", 500, ``, "SearchServer fatal error"},
		{"неверное поле", 400, `{"Error":"OrderField invalid"}`, "OrderFeld Height invalid"},
		{"другая ошибка", 400, `{"Error":"Invalid order_by"}`, "unknown bad request error: Invalid order_by"},
		{"некорректный JSON ошибки", 400, `not json`, "cant unpack error json"},
		{"некорректный JSON успеха", 200, `not json`, "cant unpack result json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			got, err := (&SearchClient{URL: server.URL}).FindUsers(SearchRequest{Limit: 2, OrderField: "Height"})
			if got != nil || err == nil || !strings.Contains(err.Error(), tc.expected) {
				t.Fatalf("ожидали ошибку %q, получили result=%v err=%v", tc.expected, got, err)
			}
		})
	}
}

func TestFindUsersNetworkError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	address := server.URL
	server.Close()
	res, err := (&SearchClient{URL: address}).FindUsers(SearchRequest{Limit: 2})
	if res != nil || err == nil || !strings.Contains(err.Error(), "unknown error") {
		t.Fatalf("ожидали сетевую ошибку, получили result=%v err=%v", res, err)
	}
}

func TestFindUsersTimeout(t *testing.T) {
	originalClient := client
	client = &http.Client{Timeout: 15 * time.Millisecond}
	t.Cleanup(func() { client = originalClient })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(80 * time.Millisecond)
		_, _ = w.Write([]byte("[]"))
	}))
	defer server.Close()
	res, err := (&SearchClient{URL: server.URL}).FindUsers(SearchRequest{Limit: 2})
	if res != nil || err == nil || !strings.Contains(err.Error(), "timeout for") {
		t.Fatalf("ожидали timeout, получили result=%v err=%v", res, err)
	}
}

func TestFindUsersWithRealSearchServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(SearchServer))
	defer server.Close()
	sc := &SearchClient{URL: server.URL + "/search"}
	got, err := sc.FindUsers(SearchRequest{Limit: 2, OrderField: "Id", OrderBy: OrderByAsc})
	if err != nil {
		t.Fatal(err)
	}
	if !got.NextPage || !reflect.DeepEqual(userIDs(got.Users), []int{0, 1}) || got.Users[0].Name != "Boyd Wolf" {
		t.Errorf("неправильный ответ интеграционного поиска: %+v", got)
	}
	_, err = sc.FindUsers(SearchRequest{Limit: 2, OrderField: "Unknown", OrderBy: OrderByAsIs})
	if err == nil || !strings.Contains(err.Error(), "OrderFeld Unknown invalid") {
		t.Errorf("ожидали ошибку неверного поля сортировки, получили %v", err)
	}
}
