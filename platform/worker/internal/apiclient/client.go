// Package apiclient est l'adaptateur HTTP du worker vers l'API /v2.
package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/fabienChaillou/platform/shared/contracts"
)

// Client parle à l'API v2.
type Client struct {
	baseURL string // ex: http://localhost:8080/v2
	http    *http.Client
	token   string
}

func New(baseURL string, httpClient *http.Client, token string) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: httpClient, token: token}
}

// StatusError permet aux activities de décider si on retry (5xx) ou pas (4xx).
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string { return fmt.Sprintf("api: HTTP %d: %s", e.Code, e.Body) }

// Retryable : 5xx et 429 uniquement.
func (e *StatusError) Retryable() bool { return e.Code >= 500 || e.Code == http.StatusTooManyRequests }

func (c *Client) UpdateAction(ctx context.Context, id string, p contracts.ActionPatch) error {
	return c.do(ctx, http.MethodPatch, "/actions/"+url.PathEscape(id), p, nil)
}

func (c *Client) UpdateWorkspace(ctx context.Context, id string, p contracts.WorkspacePatch) error {
	return c.do(ctx, http.MethodPatch, "/workspaces/"+url.PathEscape(id), p, nil)
}

type listBody[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

// ListVariables renvoie les variables d'un workspace sous forme clé → valeur.
func (c *Client) ListVariables(ctx context.Context, workspaceID string) (map[string]string, error) {
	type variable struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	all, err := listAll[variable](ctx, c, "/workspaces/"+url.PathEscape(workspaceID)+"/variables")
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(all))
	for _, v := range all {
		out[v.Key] = v.Value
	}
	return out, nil
}

// ListNamespaces renvoie les noms de namespaces déclarés dans l'API.
func (c *Client) ListNamespaces(ctx context.Context) ([]string, error) {
	type namespace struct {
		Name string `json:"name"`
	}
	all, err := listAll[namespace](ctx, c, "/namespaces")
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(all))
	for _, n := range all {
		out = append(out, n.Name)
	}
	return out, nil
}

func listAll[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	const page = 100
	var all []T
	for offset := 0; ; offset += page {
		var body listBody[T]
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s?limit=%d&offset=%d", path, page, offset), nil, &body); err != nil {
			return nil, err
		}
		all = append(all, body.Items...)
		if len(body.Items) < page {
			return all, nil
		}
	}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &StatusError{Code: resp.StatusCode, Body: string(b)}
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}
