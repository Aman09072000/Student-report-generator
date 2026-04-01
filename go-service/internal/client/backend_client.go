// Package client provides an HTTP client for communicating with the Node.js backend API.
package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sync"
	"time"

	"github.com/school-mgmt/go-service/internal/models"
)

// BackendClient is a thread-safe HTTP client that authenticates against the
// Node.js backend and exposes methods to consume its API.
//
// Locking discipline:
//   - mu protects csrfToken and httpClient state.
//   - login() must only be called while mu is NOT held (it acquires mu internally
//     where needed and makes outbound HTTP calls that must not block under the lock).
//   - doGet() acquires mu for the duration of the HTTP exchange.
type BackendClient struct {
	baseURL  string
	email    string
	password string

	httpClient *http.Client
	mu         sync.Mutex
	csrfToken  string
}

// loginRequest mirrors the body expected by POST /api/v1/auth/login.
// The backend schema uses the field name "username" for the email address.
type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// NewBackendClient creates and returns a new BackendClient.
// It initialises a cookie jar so that session cookies are persisted across requests.
func NewBackendClient(baseURL, email, password string) (*BackendClient, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create cookie jar: %w", err)
	}

	return &BackendClient{
		baseURL:  baseURL,
		email:    email,
		password: password,
		httpClient: &http.Client{
			Jar:     jar,
			Timeout: 15 * time.Second,
		},
	}, nil
}

// login authenticates against the Node.js backend.
// On success the cookie jar stores the session cookies (accessToken, refreshToken).
// The CSRF token is parsed directly from the Set-Cookie response headers so that
// it works over plain HTTP (localhost) even when the cookie is marked Secure.
func (c *BackendClient) login() error {
	body, err := json.Marshal(loginRequest{Username: c.email, Password: c.password})
	if err != nil {
		return fmt.Errorf("failed to marshal login request: %w", err)
	}

	resp, err := c.httpClient.Post(
		c.baseURL+"/api/v1/auth/login",
		"application/json",
		bytes.NewReader(body),
	)
	if err != nil {
		return fmt.Errorf("login request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("login returned HTTP %d: %s", resp.StatusCode, string(raw))
	}

	// Parse all Set-Cookie headers directly from the response.
	// This is necessary because the standard cookie jar may discard Secure cookies
	// when communicating over plain HTTP (e.g. http://localhost).
	u, _ := url.Parse(c.baseURL)
	var csrfToken string
	for _, rawCookie := range resp.Header["Set-Cookie"] {
		parsed := parseSetCookie(rawCookie)
		if parsed.Name == "csrfToken" {
			csrfToken = parsed.Value
		}
		// Manually inject the cookie into the jar so that accessToken and
		// refreshToken are available for subsequent requests.
		c.httpClient.Jar.SetCookies(u, []*http.Cookie{parsed})
	}

	if csrfToken == "" {
		return fmt.Errorf("login succeeded but no csrfToken cookie was found in the response")
	}

	// Store the CSRF token under the lock.
	c.mu.Lock()
	c.csrfToken = csrfToken
	c.mu.Unlock()

	return nil
}

// parseSetCookie converts a raw Set-Cookie header string into an *http.Cookie.
// It re-uses the standard library's header parsing via http.ReadResponse.
func parseSetCookie(raw string) *http.Cookie {
	header := http.Header{}
	header.Add("Set-Cookie", raw)
	// Build a minimal response so we can leverage the stdlib cookie parser.
	dummyResp := &http.Response{Header: header}
	cookies := dummyResp.Cookies()
	if len(cookies) > 0 {
		return cookies[0]
	}
	return &http.Cookie{}
}

// doGet performs an authenticated GET request against the backend API.
// If the first attempt returns 401 it will re-authenticate (without holding
// the mutex) and retry once.
// Callers must NOT hold mu when calling this method.
func (c *BackendClient) doGet(path string) ([]byte, error) {
	data, statusCode, err := c.rawGet(path)
	if err != nil {
		return nil, err
	}

	if statusCode == http.StatusUnauthorized {
		// Session may have expired – re-authenticate and try once more.
		if err := c.login(); err != nil {
			return nil, fmt.Errorf("re-authentication failed: %w", err)
		}
		data, statusCode, err = c.rawGet(path)
		if err != nil {
			return nil, err
		}
	}

	if statusCode != http.StatusOK {
		return nil, fmt.Errorf("backend returned HTTP %d for path %s: %s", statusCode, path, string(data))
	}

	return data, nil
}

// rawGet executes a single GET request and returns the raw body and status code.
// It acquires mu for the duration so that csrfToken and httpClient are accessed safely.
func (c *BackendClient) rawGet(path string) ([]byte, int, error) {
	req, err := http.NewRequest(http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to build request: %w", err)
	}

	c.mu.Lock()
	if c.csrfToken != "" {
		req.Header.Set("X-CSRF-Token", c.csrfToken)
	}
	c.mu.Unlock()

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("GET %s failed: %w", path, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("failed to read response body: %w", err)
	}

	return body, resp.StatusCode, nil
}

// GetStudent fetches a single student from the Node.js backend.
// It authenticates lazily on the first call and re-authenticates automatically on 401.
func (c *BackendClient) GetStudent(id string) (*models.Student, error) {
	// Check whether we need to log in first (no lock held during the HTTP call).
	c.mu.Lock()
	needsLogin := c.csrfToken == ""
	c.mu.Unlock()

	if needsLogin {
		if err := c.login(); err != nil {
			return nil, fmt.Errorf("initial authentication failed: %w", err)
		}
	}

	// doGet handles the 401 → re-login → retry cycle.
	data, err := c.doGet(fmt.Sprintf("/api/v1/students/%s", id))
	if err != nil {
		return nil, err
	}

	var student models.Student
	if err := json.Unmarshal(data, &student); err != nil {
		return nil, fmt.Errorf("failed to parse student response: %w", err)
	}

	return &student, nil
}

