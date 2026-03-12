package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type endpointConfig struct {
	createPath string
	joinPath   string
	statePath  string
	actionPath string
}

type client struct {
	baseURL    string
	httpClient *http.Client
	endpoints  endpointConfig
}

func newClient(baseURL string, timeout time.Duration, endpoints endpointConfig) *client {
	return &client{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
		endpoints: endpoints,
	}
}

func (c *client) createSession(playerName string) (map[string]any, error) {
	return c.requestJSON(http.MethodPost, c.endpoints.createPath, map[string]any{"player_name": playerName})
}

func (c *client) joinSession(sessionID string, playerName string) (map[string]any, error) {
	path := strings.ReplaceAll(c.endpoints.joinPath, "{session_id}", sessionID)
	return c.requestJSON(http.MethodPost, path, map[string]any{"player_name": playerName})
}

func (c *client) getState(sessionID, playerID string) (map[string]any, error) {
	path := strings.ReplaceAll(c.endpoints.statePath, "{session_id}", sessionID)
	if playerID != "" {
		query := url.Values{}
		query.Set("player_id", playerID)
		joiner := "?"
		if strings.Contains(path, "?") {
			joiner = "&"
		}
		path += joiner + query.Encode()
	}
	return c.requestJSON(http.MethodGet, path, nil)
}

func (c *client) submitAction(sessionID, playerID, action string, params map[string]string) (map[string]any, error) {
	path := strings.ReplaceAll(c.endpoints.actionPath, "{session_id}", sessionID)
	payload := map[string]any{
		"player_id": playerID,
		"action":    action,
	}
	for k, v := range params {
		payload[k] = v
	}
	return c.requestJSON(http.MethodPost, path, payload)
}

func (c *client) requestJSON(method, path string, payload map[string]any) (map[string]any, error) {
	fullURL := c.baseURL + path

	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshal payload: %w", err)
		}
		body = bytes.NewReader(raw)
	}

	req, err := http.NewRequest(method, fullURL, body)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("api request failed: %w", err)
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("http %d: %s", res.StatusCode, strings.TrimSpace(string(raw)))
	}

	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, nil
	}

	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode response json: %w", err)
	}
	return out, nil
}

func parseKV(pairs []string) (map[string]string, error) {
	result := make(map[string]string, len(pairs))
	for _, p := range pairs {
		parts := strings.SplitN(p, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid param %q (expected key=value)", p)
		}
		result[parts[0]] = parts[1]
	}
	return result, nil
}

func printJSON(v map[string]any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(raw))
	return nil
}

func runPlayMode(c *client, sessionID, playerID string) error {
	fmt.Println("Interactive mode started. Type 'help' for commands.")
	scanner := bufio.NewScanner(os.Stdin)

	for {
		fmt.Print("god-field> ")
		if !scanner.Scan() {
			fmt.Println("bye")
			return nil
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		switch {
		case line == "help":
			fmt.Println("Commands:\n  state\n  act <action> [key=value ...]\n  quit")
		case line == "state":
			res, err := c.getState(sessionID, playerID)
			if err != nil {
				fmt.Printf("error: %v\n", err)
				continue
			}
			if err := printJSON(res); err != nil {
				fmt.Printf("error: %v\n", err)
			}
		case strings.HasPrefix(line, "act "):
			tokens := strings.Fields(line)
			if len(tokens) < 2 {
				fmt.Println("usage: act <action> [key=value ...]")
				continue
			}
			params, err := parseKV(tokens[2:])
			if err != nil {
				fmt.Printf("error: %v\n", err)
				continue
			}
			res, err := c.submitAction(sessionID, playerID, tokens[1], params)
			if err != nil {
				fmt.Printf("error: %v\n", err)
				continue
			}
			if err := printJSON(res); err != nil {
				fmt.Printf("error: %v\n", err)
			}
		case line == "quit" || line == "exit":
			fmt.Println("bye")
			return nil
		default:
			fmt.Println("unknown command. Type 'help'.")
		}
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `God Field API CLI (Go)

Usage:
  godfield-cli [global options] <command> [command options]

Commands:
  host   Create a new session
  join   Join an existing session
  state  Fetch current game state
  act    Submit an action
  play   Start interactive mode

Global options:
`)
	flag.PrintDefaults()
}

func main() {
	var (
		baseURL    = flag.String("base-url", "", "God Field API base URL (required)")
		timeoutSec = flag.Int("timeout", 15, "HTTP timeout in seconds")
		createPath = flag.String("create-path", "/sessions", "Create session path")
		joinPath   = flag.String("join-path", "/sessions/{session_id}/join", "Join session path")
		statePath  = flag.String("state-path", "/sessions/{session_id}/state", "State path")
		actionPath = flag.String("action-path", "/sessions/{session_id}/actions", "Action path")
	)
	flag.Usage = usage
	flag.Parse()

	if strings.TrimSpace(*baseURL) == "" {
		fmt.Fprintln(os.Stderr, "error: --base-url is required")
		usage()
		os.Exit(2)
	}

	args := flag.Args()
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "error: command is required")
		usage()
		os.Exit(2)
	}

	c := newClient(
		*baseURL,
		time.Duration(*timeoutSec)*time.Second,
		endpointConfig{
			createPath: *createPath,
			joinPath:   *joinPath,
			statePath:  *statePath,
			actionPath: *actionPath,
		},
	)

	if err := run(c, args); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(c *client, args []string) error {
	cmd := args[0]
	switch cmd {
	case "host":
		fs := flag.NewFlagSet("host", flag.ContinueOnError)
		name := fs.String("name", "", "Player name")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *name == "" {
			return errors.New("host: --name is required")
		}
		res, err := c.createSession(*name)
		if err != nil {
			return err
		}
		return printJSON(res)

	case "join":
		fs := flag.NewFlagSet("join", flag.ContinueOnError)
		sessionID := fs.String("session-id", "", "Session ID")
		name := fs.String("name", "", "Player name")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *sessionID == "" || *name == "" {
			return errors.New("join: --session-id and --name are required")
		}
		res, err := c.joinSession(*sessionID, *name)
		if err != nil {
			return err
		}
		return printJSON(res)

	case "state":
		fs := flag.NewFlagSet("state", flag.ContinueOnError)
		sessionID := fs.String("session-id", "", "Session ID")
		playerID := fs.String("player-id", "", "Player ID")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *sessionID == "" {
			return errors.New("state: --session-id is required")
		}
		res, err := c.getState(*sessionID, *playerID)
		if err != nil {
			return err
		}
		return printJSON(res)

	case "act":
		fs := flag.NewFlagSet("act", flag.ContinueOnError)
		sessionID := fs.String("session-id", "", "Session ID")
		playerID := fs.String("player-id", "", "Player ID")
		action := fs.String("action", "", "Action name")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *sessionID == "" || *playerID == "" || *action == "" {
			return errors.New("act: --session-id, --player-id and --action are required")
		}
		params, err := parseKV(fs.Args())
		if err != nil {
			return err
		}
		res, err := c.submitAction(*sessionID, *playerID, *action, params)
		if err != nil {
			return err
		}
		return printJSON(res)

	case "play":
		fs := flag.NewFlagSet("play", flag.ContinueOnError)
		sessionID := fs.String("session-id", "", "Session ID")
		playerID := fs.String("player-id", "", "Player ID")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *sessionID == "" || *playerID == "" {
			return errors.New("play: --session-id and --player-id are required")
		}
		return runPlayMode(c, *sessionID, *playerID)
	default:
		return fmt.Errorf("unknown command: %s", cmd)
	}
}
