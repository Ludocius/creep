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
	"regexp"

	_ "github.com/lib/pq"
)

const uploadDir = "/srv/uploads"

var (
	db        *sql.DB
	hostShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$`)
	nameShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

type note struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

func searchNotes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	rows, err := db.Query("SELECT id, title FROM notes WHERE title LIKE $1", "%"+q+"%")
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
	if !hostShape.MatchString(host) {
		http.Error(w, "bad host", http.StatusBadRequest)
		return
	}
	out, err := exec.Command("ping", "-c", "1", "--", host).Output()
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": err == nil, "output": string(out)})
}

func attachment(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if !nameShape.MatchString(name) {
		http.NotFound(w, r)
		return
	}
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
