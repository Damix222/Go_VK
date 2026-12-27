package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
)

type XMLUser struct {
	ID        int    `xml:"id"`
	FirstName string `xml:"first_name"`
	Age       int    `xml:"age"`
	LastName  string `xml:"last_name"`
	Gender    string `xml:"gender"`
	About     string `xml:"about"`
}

type XMLRoot struct {
	Rows []XMLUser `xml:"row"`
}

func SearchServer(w http.ResponseWriter, r *http.Request) {
	data, err := os.ReadFile("dataset.xml")
	if err != nil {
		http.Error(w, "Ошибка чтения файла", http.StatusInternalServerError)
		return
	}

	var root XMLRoot

	err = xml.Unmarshal(data, &root)

	if err != nil {
		http.Error(w, "Ошибка разбора XML", http.StatusInternalServerError)
		return
	}

	users := make([]User, 0, len(root.Rows))

	for _, xmlUser := range root.Rows {
		user := User{
			ID:     xmlUser.ID,
			Name:   fmt.Sprintf("%s %s", xmlUser.FirstName, xmlUser.LastName),
			Age:    xmlUser.Age,
			About:  xmlUser.About,
			Gender: xmlUser.Gender,
		}

		users = append(users, user)
	}

	query := r.URL.Query().Get("query")

	filteredUsers := make([]User, 0)

	for _, user := range users {
		if strings.Contains(user.Name, query) || strings.Contains(user.About, query) {
			filteredUsers = append(filteredUsers, user)
		}
	}

	orderField := r.URL.Query().Get("order_field")

	orderBy := 0
	orderByStr := r.URL.Query().Get("order_by")

	if orderByStr != "" {
		orderBy, err = strconv.Atoi(orderByStr)
		if err != nil {
			http.Error(w, "Invalid order_by", http.StatusBadRequest)
			return
		}
	}

	if orderBy != 1 && orderBy != -1 && orderBy != 0 {
		http.Error(w, "Invalid order_by", http.StatusBadRequest)
		return
	}

	if orderField == "" {
		orderField = "Name"
	}

	if orderField != "Age" && orderField != "Id" && orderField != "Name" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)

		errResp := SearchErrorResponse{
			Error: ErrorBadOrderField,
		}

		json.NewEncoder(w).Encode(errResp)
		return
	}

	if orderBy != 0 {
		switch orderField {

		case "Age":
			if orderBy == 1 {
				sort.Slice(filteredUsers, func(i, j int) bool {
					return filteredUsers[i].Age < filteredUsers[j].Age
				})
			} else if orderBy == -1 {
				sort.Slice(filteredUsers, func(i, j int) bool {
					return filteredUsers[i].Age > filteredUsers[j].Age
				})
			}

		case "Id":
			if orderBy == 1 {
				sort.Slice(filteredUsers, func(i, j int) bool {
					return filteredUsers[i].ID < filteredUsers[j].ID
				})
			} else if orderBy == -1 {
				sort.Slice(filteredUsers, func(i, j int) bool {
					return filteredUsers[i].ID > filteredUsers[j].ID
				})
			}

		case "Name":
			if orderBy == 1 {
				sort.Slice(filteredUsers, func(i, j int) bool {
					return filteredUsers[i].Name < filteredUsers[j].Name
				})
			} else if orderBy == -1 {
				sort.Slice(filteredUsers, func(i, j int) bool {
					return filteredUsers[i].Name > filteredUsers[j].Name
				})
			}
		}
	}

	limit := 0
	offset := 0

	limitStr := r.URL.Query().Get("limit")
	offsetStr := r.URL.Query().Get("offset")

	if limitStr != "" {
		limit, err = strconv.Atoi(limitStr)
		if err != nil || limit < 0 {
			http.Error(w, "Invalid limit", http.StatusBadRequest)
			return
		}
	}

	if offsetStr != "" {
		offset, err = strconv.Atoi(offsetStr)
		if err != nil || offset < 0 {
			http.Error(w, "Invalid offset", http.StatusBadRequest)
			return
		}
	}

	if offset > len(filteredUsers) {
		offset = len(filteredUsers)
	}

	end := offset + limit

	if end > len(filteredUsers) {
		end = len(filteredUsers)
	}

	result := filteredUsers[offset:end]

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}
