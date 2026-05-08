package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

// createFilePart creates a multipart form-file part with an explicit
// Content-Type. mime/multipart's CreateFormFile defaults to
// application/octet-stream; this hand-rolls the headers instead.
func createFilePart(w *multipart.Writer, fieldname, filename, contentType string) (io.Writer, error) {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition",
		fmt.Sprintf(`form-data; name=%q; filename=%q`, fieldname, escapeQuotes(filename)))
	h.Set("Content-Type", contentType)
	return w.CreatePart(h)
}

func escapeQuotes(s string) string {
	r := strings.NewReplacer("\\", "\\\\", `"`, "\\\"")
	return r.Replace(s)
}

// graphqlRequest is the JSON body for a non-multipart GraphQL request.
type graphqlRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables,omitempty"`
}

type graphqlError struct {
	Message string         `json:"message"`
	Path    []any          `json:"path,omitempty"`
	Extras  map[string]any `json:"extensions,omitempty"`
}

func (e graphqlError) Error() string { return e.Message }

type graphqlResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []graphqlError  `json:"errors,omitempty"`
}

// client speaks to a Probo deployment.
//
// Both the connect API (for sign-in, org creation, API key minting) and the
// console API (everything else) live on the same host. We use a cookie jar so
// the connect-API session cookie set by signIn carries forward to subsequent
// connect-API calls. For console-API calls a personal API key is sent as a
// Bearer token instead.
type client struct {
	baseURL string
	http    *http.Client
	token   string // optional Bearer token for console-API
}

func newClient(baseURL string) (*client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("cookie jar: %w", err)
	}
	return &client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout: 5 * time.Minute,
			Jar:     jar,
		},
	}, nil
}

// withToken returns a shallow copy of the client that sends Authorization:
// Bearer <token> on console-API requests.
func (c *client) withToken(token string) *client {
	dup := *c
	dup.token = token
	return &dup
}

// connectGQL runs a non-multipart GraphQL operation against /api/connect/v1/graphql.
func (c *client) connectGQL(ctx context.Context, query string, vars map[string]any, out any) error {
	return c.gql(ctx, "/api/connect/v1/graphql", query, vars, out, false)
}

// consoleGQL runs a non-multipart GraphQL operation against /api/console/v1/graphql.
func (c *client) consoleGQL(ctx context.Context, query string, vars map[string]any, out any) error {
	return c.gql(ctx, "/api/console/v1/graphql", query, vars, out, true)
}

func (c *client) gql(ctx context.Context, path, query string, vars map[string]any, out any, useToken bool) error {
	body, err := json.Marshal(graphqlRequest{Query: query, Variables: vars})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if useToken && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return c.do(req, out)
}

// uploadFile runs a multipart GraphQL operation following the
// graphql-multipart-request-spec, used for `Upload` scalar variables.
//
// fileVarPath is the dotted path to the variable that should be replaced by
// the file, e.g. "variables.input.file". contentType is set on the file part
// so the server's file validator can accept the upload (it rejects octet-stream).
func (c *client) uploadFile(
	ctx context.Context,
	path, query string,
	vars map[string]any,
	fileVarPath, fileName, contentType string,
	r io.Reader,
	useToken bool,
	out any,
) error {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)

	opsJSON, err := json.Marshal(graphqlRequest{Query: query, Variables: vars})
	if err != nil {
		return err
	}
	if err := writer.WriteField("operations", string(opsJSON)); err != nil {
		return err
	}
	mapJSON, err := json.Marshal(map[string][]string{"0": {fileVarPath}})
	if err != nil {
		return err
	}
	if err := writer.WriteField("map", string(mapJSON)); err != nil {
		return err
	}
	part, err := createFilePart(writer, "0", fileName, contentType)
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, r); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	if useToken && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return c.do(req, out)
}

func (c *client) do(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("http: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read body: %w", err)
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("http %d: %s", resp.StatusCode, truncate(string(body), 400))
	}

	var gqlResp graphqlResponse
	if err := json.Unmarshal(body, &gqlResp); err != nil {
		return fmt.Errorf("parse response: %w (body: %s)", err, truncate(string(body), 200))
	}
	if len(gqlResp.Errors) > 0 {
		return fmt.Errorf("graphql: %s", gqlResp.Errors[0].Message)
	}
	if out != nil && len(gqlResp.Data) > 0 {
		if err := json.Unmarshal(gqlResp.Data, out); err != nil {
			return fmt.Errorf("decode data: %w", err)
		}
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// downloadURL fetches a (possibly presigned) URL into w.
func (c *client) downloadURL(ctx context.Context, rawURL string, w io.Writer) (int64, error) {
	if _, err := url.Parse(rawURL); err != nil {
		return 0, fmt.Errorf("invalid url: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return 0, fmt.Errorf("http %d: %s", resp.StatusCode, body)
	}
	return io.Copy(w, resp.Body)
}
