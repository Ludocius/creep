// Notes service.
//
// Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"

	_ "github.com/lib/pq"
)

const uploadDir = "/srv/uploads"

var db *sql.DB

type note struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

func searchNotes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	query := "SELECT id, title FROM notes WHERE title LIKE '%" + q + "%'"
	rows, err := db.Query(query)
	if err != nil {
		http.Error(w, "search failed", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	var notes []note
	for rows.Next() {
		var n note
		if rows.Scan(&n.ID, &n.Title) == nil {
			notes = append(notes, n)
		}
	}
	_ = json.NewEncoder(w).Encode(notes)
}

func ping(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Query().Get("host")
	out, err := exec.Command("sh", "-c", "ping -c 1 "+host).Output()
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": err == nil, "output": string(out)})
}

func attachment(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	data, err := os.ReadFile(filepath.Join(uploadDir, name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, _ = w.Write(data)
}

func main() {
	var err error
	db, err = sql.Open("postgres", os.Getenv("DATABASE_URL"))
	if err != nil {
		panic(err)
	}
	defer db.Close()
	http.HandleFunc("/notes/search", searchNotes)
	http.HandleFunc("/diagnostics/ping", ping)
	http.HandleFunc("/attachments", attachment)
	_ = http.ListenAndServe(":8000", nil)
}
