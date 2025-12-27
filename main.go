package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

type User struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type Novel struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Author      string    `json:"author"`
	Description string    `json:"description"`
	Filename    string    `json:"filename"`
	UploadedBy  string    `json:"uploaded_by"`
	UploadDate  time.Time `json:"upload_date"`
	Views       int       `json:"views"`
}

type Session struct {
	Username string
	ExpireAt time.Time
}

var (
	db       *sql.DB
	sessions = make(map[string]Session)
	mu       sync.RWMutex
)

func initDB() {
	var err error
	// Format: username:password@tcp(host:port)/database
	dsn := "root:@tcp(localhost:3306)/novelhub?parseTime=true"

	db, err = sql.Open("mysql", dsn)
	if err != nil {
		log.Fatal("Error connecting to database:", err)
	}

	if err = db.Ping(); err != nil {
		log.Fatal("Error pinging database:", err)
	}

	log.Println("✅ Database connected successfully!")
	log.Println("📝 Silakan register untuk membuat akun baru")
}

func hashPassword(password string) string {
	hash := sha256.Sum256([]byte(password))
	return hex.EncodeToString(hash[:])
}

func corsMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		next(w, r)
	}
}

func registerHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var user User
	if err := json.NewDecoder(r.Body).Decode(&user); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	hashedPassword := hashPassword(user.Password)

	_, err := db.Exec("INSERT INTO users (username, password) VALUES (?, ?)",
		user.Username, hashedPassword)

	if err != nil {
		if strings.Contains(err.Error(), "Duplicate entry") {
			http.Error(w, "Username already exists", http.StatusConflict)
		} else {
			http.Error(w, "Database error", http.StatusInternalServerError)
		}
		return
	}

	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]string{"message": "User registered successfully"})
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var user User
	if err := json.NewDecoder(r.Body).Decode(&user); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	var storedPassword string
	err := db.QueryRow("SELECT password FROM users WHERE username = ?", user.Username).Scan(&storedPassword)

	if err != nil || storedPassword != hashPassword(user.Password) {
		http.Error(w, "Invalid Username/Password", http.StatusUnauthorized)
		return
	}

	token := hashPassword(user.Username + time.Now().String())
	mu.Lock()
	sessions[token] = Session{
		Username: user.Username,
		ExpireAt: time.Now().Add(24 * time.Hour),
	}
	mu.Unlock()

	json.NewEncoder(w).Encode(map[string]string{
		"token":    token,
		"username": user.Username,
	})
}

func uploadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	token := r.Header.Get("Authorization")
	if token == "" {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	mu.RLock()
	session, exists := sessions[token]
	mu.RUnlock()

	if !exists || time.Now().After(session.ExpireAt) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	r.ParseMultipartForm(32 << 20)
	file, handler, err := r.FormFile("pdf")
	if err != nil {
		http.Error(w, "Failed to get file", http.StatusBadRequest)
		return
	}
	defer file.Close()

	os.MkdirAll("./uploads", os.ModePerm)
	filename := fmt.Sprintf("%d_%s", time.Now().Unix(), handler.Filename)
	dst, err := os.Create("./uploads/" + filename)
	if err != nil {
		http.Error(w, "Failed to save file", http.StatusInternalServerError)
		return
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		http.Error(w, "Failed to save file", http.StatusInternalServerError)
		return
	}

	novelID := hashPassword(filename)[:16]
	title := r.FormValue("title")
	author := r.FormValue("author")
	description := r.FormValue("description")

	_, err = db.Exec(`INSERT INTO novels (id, title, author, description, filename, uploaded_by) 
		VALUES (?, ?, ?, ?, ?, ?)`,
		novelID, title, author, description, filename, session.Username)

	if err != nil {
		http.Error(w, "Failed to save novel data", http.StatusInternalServerError)
		return
	}

	novel := Novel{
		ID:          novelID,
		Title:       title,
		Author:      author,
		Description: description,
		Filename:    filename,
		UploadedBy:  session.Username,
		UploadDate:  time.Now(),
		Views:       0,
	}

	json.NewEncoder(w).Encode(novel)
}

func getNovelsHandler(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query("SELECT id, title, author, description, filename, uploaded_by, upload_date, views FROM novels ORDER BY upload_date DESC")
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	novels := []Novel{}
	for rows.Next() {
		var novel Novel
		err := rows.Scan(&novel.ID, &novel.Title, &novel.Author, &novel.Description,
			&novel.Filename, &novel.UploadedBy, &novel.UploadDate, &novel.Views)
		if err != nil {
			continue
		}
		novels = append(novels, novel)
	}

	json.NewEncoder(w).Encode(novels)
}



// Binary Search rekursif
func binarySearchRecursive(arr []Novel, keyword string, low, high int) []Novel {
	if low > high {
		return []Novel{}
	}

	mid := (low + high) / 2
	midTitle := strings.ToLower(arr[mid].Title)
	keywordLower := strings.ToLower(keyword)

	result := []Novel{}

	if strings.Contains(midTitle, keywordLower) ||
		strings.Contains(strings.ToLower(arr[mid].Author), keywordLower) ||
		strings.Contains(strings.ToLower(arr[mid].Description), keywordLower) {
		result = append(result, arr[mid])
	}

	leftResults := binarySearchRecursive(arr, keyword, low, mid-1)
	rightResults := binarySearchRecursive(arr, keyword, mid+1, high)

	result = append(result, leftResults...)
	result = append(result, rightResults...)

	return result
}

func searchHandler(w http.ResponseWriter, r *http.Request) {
	keyword := r.URL.Query().Get("keyword")
	if keyword == "" {
		http.Error(w, "Keyword required", http.StatusBadRequest)
		return
	}

	rows, err := db.Query("SELECT id, title, author, description, filename, uploaded_by, upload_date, views FROM novels")
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	novels := []Novel{}
	for rows.Next() {
		var novel Novel
		err := rows.Scan(&novel.ID, &novel.Title, &novel.Author, &novel.Description,
			&novel.Filename, &novel.UploadedBy, &novel.UploadDate, &novel.Views)
		if err != nil {
			continue
		}
		novels = append(novels, novel)
	}

	sort.Slice(novels, func(i, j int) bool {
		return strings.ToLower(novels[i].Title) < strings.ToLower(novels[j].Title)
	})

	results := binarySearchRecursive(novels, keyword, 0, len(novels)-1)
	json.NewEncoder(w).Encode(results)
}

// Sorting iteratif untuk popularitas
func getPopularNovelsHandler(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query("SELECT id, title, author, description, filename, uploaded_by, upload_date, views FROM novels")
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	novels := []Novel{}
	for rows.Next() {
		var novel Novel
		err := rows.Scan(&novel.ID, &novel.Title, &novel.Author, &novel.Description,
			&novel.Filename, &novel.UploadedBy, &novel.UploadDate, &novel.Views)
		if err != nil {
			continue
		}
		novels = append(novels, novel)
	}

	// Sorting menggunakan iterasi manual (bubble sort)
	for i := 0; i < len(novels); i++ {
		for j := i + 1; j < len(novels); j++ {
			if novels[i].Views < novels[j].Views {
				novels[i], novels[j] = novels[j], novels[i]
			}
		}
	}

	limit := 10
	if len(novels) < limit {
		limit = len(novels)
	}

	json.NewEncoder(w).Encode(novels[:limit])
}

func incrementViewHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var data map[string]string
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	novelID := data["id"]

	_, err := db.Exec("UPDATE novels SET views = views + 1 WHERE id = ?", novelID)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}

	var novel Novel
	err = db.QueryRow("SELECT id, title, author, description, filename, uploaded_by, upload_date, views FROM novels WHERE id = ?",
		novelID).Scan(&novel.ID, &novel.Title, &novel.Author, &novel.Description,
		&novel.Filename, &novel.UploadedBy, &novel.UploadDate, &novel.Views)

	if err != nil {
		http.Error(w, "Novel not found", http.StatusNotFound)
		return
	}

	json.NewEncoder(w).Encode(novel)
}

func downloadHandler(w http.ResponseWriter, r *http.Request) {
	filename := r.URL.Query().Get("file")
	if filename == "" {
		http.Error(w, "Filename required", http.StatusBadRequest)
		return
	}

	filepath := "./uploads/" + filename
	http.ServeFile(w, r, filepath)
}

func main() {
	// Initialize database
	initDB()
	defer db.Close()

	http.HandleFunc("/api/register", corsMiddleware(registerHandler))
	http.HandleFunc("/api/login", corsMiddleware(loginHandler))
	http.HandleFunc("/api/upload", corsMiddleware(uploadHandler))
	http.HandleFunc("/api/novels", corsMiddleware(getNovelsHandler))
	http.HandleFunc("/api/search", corsMiddleware(searchHandler))
	http.HandleFunc("/api/popular", corsMiddleware(getPopularNovelsHandler))
	http.HandleFunc("/api/view", corsMiddleware(incrementViewHandler))
	http.HandleFunc("/api/download", corsMiddleware(downloadHandler))

	// Serve static files
	fs := http.FileServer(http.Dir("./static"))
	http.Handle("/", fs)

	fmt.Println("🚀 Server running on http://localhost:8080")
	fmt.Println("📊 Database: MySQL (novelhub)")
	log.Fatal(http.ListenAndServe(":8080", nil))
}