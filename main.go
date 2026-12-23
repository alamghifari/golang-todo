package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

type Todo struct {
	ID   int64  `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
}

type Server struct {
	db *sql.DB
}

// ---------- helper ----------

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func serverError(w http.ResponseWriter, err error) {
	log.Println("error:", err)
	writeError(w, http.StatusInternalServerError, "terjadi kesalahan pada server")
}

func parseID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id harus berupa angka")
		return 0, false
	}
	return id, true
}

// ---------- handler ----------

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT id, text, done FROM todos ORDER BY id`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()

	todos := []Todo{}
	for rows.Next() {
		var t Todo
		if err := rows.Scan(&t.ID, &t.Text, &t.Done); err != nil {
			serverError(w, err)
			return
		}
		todos = append(todos, t)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, todos)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	var t Todo
	err := s.db.QueryRowContext(r.Context(),
		`SELECT id, text, done FROM todos WHERE id = ?`, id,
	).Scan(&t.ID, &t.Text, &t.Done)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "todo tidak ditemukan")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	if input.Text == "" {
		writeError(w, http.StatusBadRequest, "text wajib diisi")
		return
	}

	res, err := s.db.ExecContext(r.Context(),
		`INSERT INTO todos (text) VALUES (?)`, input.Text)
	if err != nil {
		serverError(w, err)
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, Todo{ID: id, Text: input.Text, Done: false})
}

func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	var input struct {
		Text string `json:"text"`
		Done bool   `json:"done"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	if input.Text == "" {
		writeError(w, http.StatusBadRequest, "text wajib diisi")
		return
	}

	res, err := s.db.ExecContext(r.Context(),
		`UPDATE todos SET text = ?, done = ? WHERE id = ?`,
		input.Text, input.Done, id)
	if err != nil {
		serverError(w, err)
		return
	}
	n, err := res.RowsAffected()
	if err != nil {
		serverError(w, err)
		return
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "todo tidak ditemukan")
		return
	}
	writeJSON(w, http.StatusOK, Todo{ID: id, Text: input.Text, Done: input.Done})
}

func (s *Server) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	res, err := s.db.ExecContext(r.Context(), `DELETE FROM todos WHERE id = ?`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	n, err := res.RowsAffected()
	if err != nil {
		serverError(w, err)
		return
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "todo tidak ditemukan")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- middleware ----------

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "http://localhost:5173")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---------- main ----------

func main() {
	// dsn := os.Getenv("DATABASE_URL")
	// if dsn == "" {
	// 	dsn = "todo_user:todo_pass@tcp(localhost:3306)/todo_db?parseTime=true&clientFoundRows=true&charset=utf8mb4"
	// }

	// Tidb
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "2EpGw7EacENM9sw.root:jG7mAbU8pho72tqf@tcp(gateway01.ap-southeast-1.prod.aws.tidbcloud.com:4000)/todo_db?charset=utf8mb4&tls=true&parseTime=true"
	}

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		log.Fatal("gagal membuka koneksi: ", err)
	}
	defer db.Close()

	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		log.Fatal("gagal konek ke database: ", err)
	}
	log.Println("Terhubung ke database")

	srv := &Server{db: db}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /todos", srv.list)
	mux.HandleFunc("GET /todos/{id}", srv.get)
	mux.HandleFunc("POST /todos", srv.create)
	mux.HandleFunc("PUT /todos/{id}", srv.update)
	mux.HandleFunc("DELETE /todos/{id}", srv.delete)

	// port := os.Getenv("PORT")
	// if port == "" {
	// 	port = "8080"
	// }
	// log.Printf("Server jalan di 0.0.0.0:%s", port)
	// log.Fatal(http.ListenAndServe("0.0.0.0:"+port, cors(mux)))

	log.Println("Server jalan di http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", cors(mux)))
}
