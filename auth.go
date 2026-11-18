package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

const (
	keyringService = "solidtime-mcp"
	sessionKey     = "session"
	accessKey      = "access-token"
	callbackAddr   = "127.0.0.1:8766"
	redirectURL    = "http://" + callbackAddr + "/callback"
)

var errSignedOut = errors.New("not signed in: run `solidtime-mcp login` in a terminal")

// session is split across two keychain entries because the access and refresh
// tokens together exceed the macOS keychain item size limit.
type session struct {
	URL          string    `json:"url"`
	ClientID     string    `json:"client_id"`
	RefreshToken string    `json:"refresh_token"`
	Expiry       time.Time `json:"expiry"`
	accessToken  string
}

func (s *session) config() *oauth2.Config {
	return &oauth2.Config{
		ClientID:    s.ClientID,
		RedirectURL: redirectURL,
		Scopes:      []string{"*"},
		Endpoint: oauth2.Endpoint{
			AuthURL:   s.URL + "/oauth/authorize",
			TokenURL:  s.URL + "/oauth/token",
			AuthStyle: oauth2.AuthStyleInParams,
		},
	}
}

func (s *session) setToken(token *oauth2.Token) {
	s.accessToken = token.AccessToken
	s.RefreshToken = token.RefreshToken
	s.Expiry = token.Expiry
}

func (s *session) save() error {
	encoded, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := keyring.Set(keyringService, sessionKey, string(encoded)); err != nil {
		return fmt.Errorf("saving session to keychain: %w", err)
	}
	if err := keyring.Set(keyringService, accessKey, s.accessToken); err != nil {
		return fmt.Errorf("saving access token to keychain: %w", err)
	}
	return nil
}

func loadSession() (*session, error) {
	encoded, err := keyring.Get(keyringService, sessionKey)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, errSignedOut
	}
	if err != nil {
		return nil, fmt.Errorf("reading session from keychain: %w", err)
	}
	var s session
	if err := json.Unmarshal([]byte(encoded), &s); err != nil {
		return nil, fmt.Errorf("decoding session: %w", err)
	}
	s.accessToken, err = keyring.Get(keyringService, accessKey)
	if err != nil {
		return nil, errSignedOut
	}
	return &s, nil
}

// validAccessToken refreshes the access token when it has expired and persists
// the rotated refresh token.
func (s *session) validAccessToken(ctx context.Context) (string, error) {
	current := &oauth2.Token{AccessToken: s.accessToken, RefreshToken: s.RefreshToken, Expiry: s.Expiry}
	token, err := s.config().TokenSource(ctx, current).Token()
	if err != nil {
		return "", fmt.Errorf("refreshing token, run `solidtime-mcp login` again: %w", err)
	}
	if token.AccessToken != s.accessToken {
		s.setToken(token)
		if err := s.save(); err != nil {
			return "", err
		}
	}
	return token.AccessToken, nil
}

func login(ctx context.Context, baseURL, clientID string) error {
	s := &session{URL: strings.TrimRight(baseURL, "/"), ClientID: clientID}
	conf := s.config()
	state := oauth2.GenerateVerifier()
	verifier := oauth2.GenerateVerifier()

	listener, err := net.Listen("tcp", callbackAddr)
	if err != nil {
		return fmt.Errorf("listening for the sign-in callback: %w", err)
	}

	type callback struct {
		code string
		err  error
	}
	received := make(chan callback, 1)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		query := r.URL.Query()
		result := callback{code: query.Get("code")}
		switch {
		case query.Get("state") != state:
			result.err = errors.New("state mismatch in sign-in callback")
		case query.Get("error") != "":
			result.err = fmt.Errorf("sign-in refused: %s", query.Get("error"))
		case result.code == "":
			result.err = errors.New("sign-in callback carried no code")
		}
		if result.err != nil {
			http.Error(w, result.err.Error(), http.StatusBadRequest)
		} else {
			fmt.Fprintln(w, "Signed in to Solidtime. You can close this tab.")
		}
		select {
		case received <- result:
		default:
		}
	})}
	go server.Serve(listener)
	defer server.Close()

	authURL := conf.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))
	fmt.Println("Sign in to Solidtime in your browser:\n\n" + authURL)
	openBrowser(authURL)

	var result callback
	select {
	case result = <-received:
	case <-ctx.Done():
		return ctx.Err()
	}
	if result.err != nil {
		return result.err
	}

	token, err := conf.Exchange(ctx, result.code, oauth2.VerifierOption(verifier))
	if err != nil {
		return fmt.Errorf("exchanging sign-in code: %w", err)
	}
	s.setToken(token)
	return s.save()
}

func openBrowser(target string) {
	command := map[string][]string{
		"darwin":  {"open"},
		"windows": {"rundll32", "url.dll,FileProtocolHandler"},
	}[runtime.GOOS]
	if command == nil {
		command = []string{"xdg-open"}
	}
	_ = exec.Command(command[0], append(command[1:], target)...).Start()
}
