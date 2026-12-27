package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

type ColumnInfo struct {
	Name          string
	Type          string
	Nullable      bool
	AutoIncrement bool
}

type TableInfo struct {
	Name       string
	PrimaryKey string
	Columns    []ColumnInfo
}

type DBExplorer struct {
	db     *sql.DB
	tables map[string]TableInfo
}

func NewDBExplorer(db *sql.DB) (http.Handler, error) {
	rows, err := db.Query("SHOW TABLES")
	if err != nil {
		return nil, err
	}

	tableNames := []string{}

	for rows.Next() {
		var tableName string

		err = rows.Scan(&tableName)
		if err != nil {
			rows.Close()
			return nil, err
		}

		tableNames = append(tableNames, tableName)
	}

	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}

	if err = rows.Close(); err != nil {
		return nil, err
	}

	listTables := make(map[string]TableInfo)

	for _, v := range tableNames {
		safeName := strings.ReplaceAll(v, "`", "``")
		request := fmt.Sprintf(
			"SHOW FULL COLUMNS FROM `%s`",
			safeName,
		)

		columnRows, err := db.Query(request)
		if err != nil {
			return nil, err
		}

		table := TableInfo{
			Name: v,
		}

		for columnRows.Next() {
			var field string
			var columnType string
			var collation sql.NullString
			var nullable string
			var key string
			var defaultValue sql.NullString
			var extra string
			var privileges string
			var comment string

			err = columnRows.Scan(
				&field,
				&columnType,
				&collation,
				&nullable,
				&key,
				&defaultValue,
				&extra,
				&privileges,
				&comment,
			)

			if err != nil {
				columnRows.Close()
				return nil, err
			}

			col := ColumnInfo{
				Name:          field,
				Type:          columnType,
				Nullable:      nullable == "YES",
				AutoIncrement: strings.Contains(extra, "auto_increment"),
			}

			table.Columns = append(table.Columns, col)

			if key == "PRI" {
				table.PrimaryKey = field
			}
		}

		if err = columnRows.Err(); err != nil {
			columnRows.Close()
			return nil, err
		}

		if err = columnRows.Close(); err != nil {
			return nil, err
		}

		listTables[v] = table
	}

	explorer := DBExplorer{
		db:     db,
		tables: listTables,
	}

	return &explorer, nil
}

func (e *DBExplorer) ServeHTTP(
	w http.ResponseWriter,
	r *http.Request,
) {
	if r.Method == "GET" && r.URL.Path == "/" {
		tables := make([]string, 0)

		for _, v := range e.tables {
			tables = append(tables, v.Name)
		}

		sort.Strings(tables)

		w.Header().Set("Content-Type", "application/json")

		data := map[string]map[string][]string{
			"response": {
				"tables": tables,
			},
		}

		err := json.NewEncoder(w).Encode(data)
		if err != nil {
			log.Println(err)
			return
		}
		return
	}

	path := r.URL.Path
	path = strings.Trim(path, "/")
	parts := strings.Split(path, "/")

	tableName := parts[0]

	table, ok := e.tables[tableName]

	if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)

		data := map[string]string{"error": "unknown table"}
		json.NewEncoder(w).Encode(data)
		return
	}

	if r.Method == "GET" {
		if len(parts) == 1 {
			limitString := r.URL.Query().Get("limit")
			offsetString := r.URL.Query().Get("offset")

			limit, err := strconv.Atoi(limitString)
			if err != nil {
				limit = 5
			}
			offset, err := strconv.Atoi(offsetString)
			if err != nil {
				offset = 0
			}

			safeName := strings.ReplaceAll(table.Name, "`", "``")

			request := fmt.Sprintf(
				"SELECT * FROM `%s` LIMIT ? OFFSET ?",
				safeName,
			)

			rows, err := e.db.Query(request, limit, offset)
			if err != nil {
				log.Println(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			defer rows.Close()

			columns, err := rows.Columns()
			if err != nil {
				log.Println(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			records := make([]map[string]any, 0)

			for rows.Next() {
				values := make([]any, len(columns))
				pointers := make([]any, len(columns))

				for i := range values {
					pointers[i] = &values[i]
				}

				err := rows.Scan(pointers...)
				if err != nil {
					log.Println(err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}

				record := make(map[string]any)

				for i, column := range columns {
					value := values[i]

					if b, ok := value.([]byte); ok {
						value = string(b)
					}

					record[column] = value
				}

				records = append(records, record)
			}

			if err := rows.Err(); err != nil {
				log.Println(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			w.Header().Set("Content-Type", "application/json")

			data := map[string]any{
				"response": map[string]any{
					"records": records,
				},
			}

			if err := json.NewEncoder(w).Encode(data); err != nil {
				log.Println(err)
			}

			return
		}

		if len(parts) == 2 {
			id := parts[1]
			safeName := strings.ReplaceAll(table.Name, "`", "``")
			safePrimaryKey := strings.ReplaceAll(table.PrimaryKey, "`", "``")

			request := fmt.Sprintf(
				"SELECT * from `%s` WHERE `%s` = ?",
				safeName,
				safePrimaryKey,
			)

			rows, err := e.db.Query(request, id)
			if err != nil {
				log.Println(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			defer rows.Close()

			columns, err := rows.Columns()
			if err != nil {
				log.Println(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			if !(rows.Next()) {
				if err := rows.Err(); err != nil {
					log.Print(err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				} else {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusNotFound)
					data := map[string]string{"error": "record not found"}
					if err := json.NewEncoder(w).Encode(data); err != nil {
						log.Print(err)
					}
					return
				}
			}

			values := make([]any, len(columns))
			pointers := make([]any, len(columns))

			for i := range values {
				pointers[i] = &values[i]
			}

			err = rows.Scan(pointers...)

			if err != nil {
				log.Println(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			record := make(map[string]any)

			for i, column := range columns {
				value := values[i]

				if b, ok := value.([]byte); ok {
					value = string(b)
				}

				record[column] = value
			}

			w.Header().Set("Content-Type", "application/json")

			data := map[string]any{
				"response": map[string]any{
					"record": record,
				},
			}

			if err := json.NewEncoder(w).Encode(data); err != nil {
				log.Print(err)
			}

			return
		}
	}

	if r.Method == "DELETE" {
		if len(parts) == 2 {
			id := parts[1]
			safeName := strings.ReplaceAll(table.Name, "`", "``")
			safePrimaryKey := strings.ReplaceAll(table.PrimaryKey, "`", "``")
			request := fmt.Sprintf("DELETE FROM `%s` WHERE `%s` = ?",
				safeName,
				safePrimaryKey,
			)

			result, err := e.db.Exec(request, id)

			if err != nil {
				log.Println(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			deleted, err := result.RowsAffected()
			if err != nil {
				log.Println(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			w.Header().Set("Content-Type", "application/json")

			data := map[string]any{
				"response": map[string]int64{
					"deleted": deleted,
				},
			}

			if err := json.NewEncoder(w).Encode(data); err != nil {
				log.Println(err)
			}

			return
		}
	}

	if r.Method == "PUT" {
		if len(parts) == 1 {
			var body map[string]any

			err := json.NewDecoder(r.Body).Decode(&body)
			if err != nil {
				log.Println(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			columns := make([]string, 0)
			placeholders := make([]string, 0)
			args := make([]any, 0)

			for _, column := range table.Columns {
				if column.AutoIncrement {
					continue
				}

				value, ok := body[column.Name]

				if !ok {
					if column.Nullable {
						value = nil
					} else {
						switch {
						case strings.HasPrefix(column.Type, "varchar"),
							strings.HasPrefix(column.Type, "text"):
							value = ""
						case strings.HasPrefix(column.Type, "int"):
							value = 0
						case column.valueType() == "string":
							value = ""
						default:
							value = 0
						}

					}
				}

				if ok && !column.validValue(value) {
					invalidField(w, column.Name)
					return
				}

				columns = append(columns, quoteName(column.Name))
				placeholders = append(placeholders, "?")
				args = append(args, value)
			}

			request := fmt.Sprintf(
				"INSERT INTO %s (%s) VALUES (%s)",
				quoteName(table.Name),
				strings.Join(columns, ", "),
				strings.Join(placeholders, ", "),
			)

			result, err := e.db.Exec(request, args...)
			if err != nil {
				log.Println(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			id, err := result.LastInsertId()
			if err != nil {
				log.Println(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			writeResult(w, table.PrimaryKey, id)
			return
		}
	}

	if r.Method == "POST" && len(parts) == 2 {
		var body map[string]any

		err := json.NewDecoder(r.Body).Decode(&body)
		if err != nil {
			log.Println(err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		updates := make([]string, 0)
		args := make([]any, 0)

		for _, column := range table.Columns {
			value, ok := body[column.Name]
			if !ok {
				continue
			}

			if column.Name == table.PrimaryKey || !column.validValue(value) {
				invalidField(w, column.Name)
				return
			}

			updates = append(updates, quoteName(column.Name)+" = ?")
			args = append(args, value)
		}

		if len(updates) == 0 {
			writeResult(w, "updated", 0)
			return
		}

		request := fmt.Sprintf(
			"UPDATE %s SET %s WHERE %s = ?",
			quoteName(table.Name),
			strings.Join(updates, ", "),
			quoteName(table.PrimaryKey),
		)
		args = append(args, parts[1])

		result, err := e.db.Exec(request, args...)
		if err != nil {
			log.Println(err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		updated, err := result.RowsAffected()
		if err != nil {
			log.Println(err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		writeResult(w, "updated", updated)
		return
	}

	http.NotFound(w, r)
}

func quoteName(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func (column ColumnInfo) valueType() string {
	base, _, _ := strings.Cut(column.Type, "(")
	base, _, _ = strings.Cut(base, " ")

	switch base {
	case "tinyint", "smallint", "mediumint", "int", "bigint":
		return "int"
	case "float", "double", "decimal":
		return "float"
	default:
		return "string"
	}
}

func (column ColumnInfo) validValue(value any) bool {
	if value == nil {
		return column.Nullable
	}

	// JSON-декодер читает все числа как float64.
	switch column.valueType() {
	case "int":
		number, ok := value.(float64)
		return ok && number == float64(int64(number))
	case "float":
		_, ok := value.(float64)
		return ok
	default:
		_, ok := value.(string)
		return ok
	}
}

func invalidField(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	data := map[string]string{"error": fmt.Sprintf("field %s have invalid type", name)}
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Println(err)
	}
}

func writeResult(w http.ResponseWriter, key string, value int64) {
	w.Header().Set("Content-Type", "application/json")
	data := map[string]map[string]int64{
		"response": {key: value},
	}
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Println(err)
	}
}
