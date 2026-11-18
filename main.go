package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const apiPrefix = "/api/v1"

var httpClient = &http.Client{Timeout: 30 * time.Second}

type readInput struct {
	Path  string `json:"path" jsonschema:"path under /api/v1, e.g. /users/me/memberships or /organizations/{organization}/time-entries"`
	Query string `json:"query,omitempty" jsonschema:"raw query string, e.g. start=2026-11-01T00:00:00Z&project_ids[]=uuid"`
}

type writeInput struct {
	Method string         `json:"method" jsonschema:"POST, PUT, PATCH or DELETE"`
	Path   string         `json:"path" jsonschema:"path under /api/v1, e.g. /organizations/{organization}/time-entries"`
	Query  string         `json:"query,omitempty" jsonschema:"raw query string"`
	Body   map[string]any `json:"body,omitempty" jsonschema:"JSON request body"`
}

func call(ctx context.Context, method, endpoint, query string, body map[string]any) (*mcp.CallToolResult, any, error) {
	s, err := loadSession()
	if err != nil {
		return nil, nil, err
	}
	token, err := s.validAccessToken(ctx)
	if err != nil {
		return nil, nil, err
	}

	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, nil, fmt.Errorf("encoding body: %w", err)
		}
		payload = bytes.NewReader(encoded)
	}

	target := s.URL + apiPrefix + path.Clean("/"+endpoint)
	if query != "" {
		target += "?" + query
	}
	req, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := httpClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()

	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("reading response: %w", err)
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: res.Status + "\n" + string(data)}},
		IsError: res.StatusCode >= http.StatusBadRequest,
	}, nil, nil
}

func serve(ctx context.Context) error {
	server := mcp.NewServer(&mcp.Implementation{Name: "solidtime", Version: "0.1.0"}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "solidtime_read",
		Description: "GET any Solidtime REST API endpoint as the signed-in user. Organisation IDs come from /users/me/memberships.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in readInput) (*mcp.CallToolResult, any, error) {
		return call(ctx, http.MethodGet, in.Path, in.Query, nil)
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "solidtime_write",
		Description: "POST, PUT, PATCH or DELETE any Solidtime REST API endpoint as the signed-in user.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in writeInput) (*mcp.CallToolResult, any, error) {
		method := strings.ToUpper(in.Method)
		switch method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			return call(ctx, method, in.Path, in.Query, in.Body)
		}
		return nil, nil, fmt.Errorf("unsupported method %q", in.Method)
	})

	return server.Run(ctx, &mcp.StdioTransport{})
}

func runLogin(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("login", flag.ExitOnError)
	baseURL := flags.String("url", "", "Solidtime base URL, e.g. https://time.example.com")
	clientID := flags.String("client-id", "", "ID of the public Passport client registered for "+redirectURL)
	flags.Parse(args)
	if *baseURL == "" || *clientID == "" {
		flags.Usage()
		return fmt.Errorf("-url and -client-id are required")
	}
	if err := login(ctx, *baseURL, *clientID); err != nil {
		return err
	}
	fmt.Println("\nSigned in. Tokens stored in the system keychain.")
	return nil
}

func main() {
	log.SetFlags(0)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	var err error
	if len(os.Args) > 1 && os.Args[1] == "login" {
		err = runLogin(ctx, os.Args[2:])
	} else {
		err = serve(ctx)
	}
	if err != nil {
		log.Fatal(err)
	}
}
