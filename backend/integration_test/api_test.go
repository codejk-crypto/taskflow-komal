// Package integration_test contains end-to-end tests that run against a real
// PostgreSQL database. Set TEST_DATABASE_URL to a valid connection string before
// running; tests are skipped automatically if the variable is absent.
//
// Example:
//
//	TEST_DATABASE_URL="postgres://taskflow:secret@localhost:5432/taskflow_test?sslmode=disable" \
//	    go test ./integration_test/... -v
package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/komalj/taskflow/internal/auth"
	"github.com/komalj/taskflow/internal/database"
	"github.com/komalj/taskflow/internal/project"
	"github.com/komalj/taskflow/internal/task"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// testServer builds a test HTTP server and returns it along with a teardown func.
func testServer(t *testing.T) *httptest.Server {
	t.Helper()

	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL not set — skipping integration tests")
	}

	db, err := database.Connect(dbURL)
	if err != nil {
		t.Fatalf("connecting to test database: %v", err)
	}

	if err := database.RunMigrations(dbURL); err != nil {
		t.Fatalf("running test migrations: %v", err)
	}

	jwtSecret := "test-secret-for-integration-tests"

	// Clean slate for each test run.
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM tasks`)
		_, _ = db.Exec(`DELETE FROM projects`)
		_, _ = db.Exec(`DELETE FROM users`)
		db.Close()
	})

	r := chi.NewRouter()
	r.Use(middleware.Recoverer)

	authHandler := auth.NewHandler(db, jwtSecret)
	projectHandler := project.NewHandler(db)
	taskHandler := task.NewHandler(db)
	jwtMiddleware := auth.NewMiddleware(jwtSecret)

	r.Post("/auth/register", authHandler.Register)
	r.Post("/auth/login", authHandler.Login)

	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware.Authenticate)
		r.Get("/projects", projectHandler.List)
		r.Post("/projects", projectHandler.Create)
		r.Get("/projects/{id}", projectHandler.Get)
		r.Patch("/projects/{id}", projectHandler.Update)
		r.Delete("/projects/{id}", projectHandler.Delete)
		r.Get("/projects/{id}/tasks", taskHandler.List)
		r.Post("/projects/{id}/tasks", taskHandler.Create)
		r.Get("/projects/{id}/stats", taskHandler.Stats)
		r.Patch("/tasks/{id}", taskHandler.Update)
		r.Delete("/tasks/{id}", taskHandler.Delete)
	})

	return httptest.NewServer(r)
}

// post is a helper that sends a JSON POST and decodes the response body.
func post(t *testing.T, srv *httptest.Server, path string, body any, token string) (*http.Response, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	var result map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&result)
	resp.Body.Close()
	return resp, result
}

// get is a helper for GET requests.
func get(t *testing.T, srv *httptest.Server, path, token string) (*http.Response, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	var result map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&result)
	resp.Body.Close()
	return resp, result
}

// ─── Test: POST /auth/register ──────────────────────────────────────────────

func TestRegister_HappyPath(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	resp, body := post(t, srv, "/auth/register", map[string]any{
		"name":     "Alice",
		"email":    "alice@example.com",
		"password": "password123",
	}, "")

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %v", resp.StatusCode, body)
	}
	if body["token"] == nil {
		t.Error("expected token in response")
	}
	user, ok := body["user"].(map[string]any)
	if !ok {
		t.Fatal("expected user object in response")
	}
	if user["email"] != "alice@example.com" {
		t.Errorf("expected email alice@example.com, got %v", user["email"])
	}
}

func TestRegister_MissingFields(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	resp, body := post(t, srv, "/auth/register", map[string]any{
		"email": "bob@example.com",
		// missing name and password
	}, "")

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", resp.StatusCode)
	}
	if body["error"] != "validation failed" {
		t.Errorf("expected validation failed error, got %v", body["error"])
	}
}

func TestRegister_DuplicateEmail(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	payload := map[string]any{
		"name":     "Carol",
		"email":    "carol@example.com",
		"password": "password123",
	}
	post(t, srv, "/auth/register", payload, "") // first registration

	resp, body := post(t, srv, "/auth/register", payload, "") // duplicate
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for duplicate email, got %d: %v", resp.StatusCode, body)
	}
}

// ─── Test: POST /auth/login ──────────────────────────────────────────────────

func TestLogin_HappyPath(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	post(t, srv, "/auth/register", map[string]any{
		"name": "Dave", "email": "dave@example.com", "password": "password123",
	}, "")

	resp, body := post(t, srv, "/auth/login", map[string]any{
		"email": "dave@example.com", "password": "password123",
	}, "")

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %v", resp.StatusCode, body)
	}
	if body["token"] == nil {
		t.Error("expected token in login response")
	}
}

func TestLogin_WrongPassword(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	post(t, srv, "/auth/register", map[string]any{
		"name": "Eve", "email": "eve@example.com", "password": "password123",
	}, "")

	resp, _ := post(t, srv, "/auth/login", map[string]any{
		"email": "eve@example.com", "password": "wrongpassword",
	}, "")

	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
}

// ─── Test: Projects CRUD ─────────────────────────────────────────────────────

func TestProjects_CreateAndList(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	// Register and get token.
	_, regBody := post(t, srv, "/auth/register", map[string]any{
		"name": "Frank", "email": "frank@example.com", "password": "password123",
	}, "")
	token := regBody["token"].(string)

	// Create a project.
	resp, body := post(t, srv, "/projects", map[string]any{
		"name":        "Test Project",
		"description": "Integration test project",
	}, token)

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %v", resp.StatusCode, body)
	}
	projectID := fmt.Sprintf("%v", body["id"])
	if projectID == "" || projectID == "<nil>" {
		t.Fatal("expected project id in response")
	}

	// List projects.
	listResp, listBody := get(t, srv, "/projects", token)
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", listResp.StatusCode)
	}
	projects, ok := listBody["projects"].([]any)
	if !ok || len(projects) == 0 {
		t.Errorf("expected at least one project in list, got: %v", listBody)
	}
}

func TestProjects_Unauthorized(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	resp, _ := get(t, srv, "/projects", "") // no token
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
}

// ─── Test: Task creation ─────────────────────────────────────────────────────

func TestTasks_CreateAndList(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	_, regBody := post(t, srv, "/auth/register", map[string]any{
		"name": "Grace", "email": "grace@example.com", "password": "password123",
	}, "")
	token := regBody["token"].(string)

	_, projBody := post(t, srv, "/projects", map[string]any{
		"name": "Task Test Project",
	}, token)
	projectID := fmt.Sprintf("%v", projBody["id"])

	resp, body := post(t, srv, "/projects/"+projectID+"/tasks", map[string]any{
		"title":    "First Task",
		"status":   "todo",
		"priority": "high",
	}, token)

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %v", resp.StatusCode, body)
	}
	if body["id"] == nil {
		t.Error("expected task id in response")
	}

	listResp, listBody := get(t, srv, "/projects/"+projectID+"/tasks", token)
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", listResp.StatusCode)
	}
	tasks, ok := listBody["tasks"].([]any)
	if !ok || len(tasks) == 0 {
		t.Error("expected at least one task")
	}
}
