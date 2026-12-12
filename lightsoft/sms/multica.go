package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// errIssueGone means the conversation issue was deleted (or the relay lost
// access to it); the next message starts a new conversation.
var errIssueGone = errors.New("conversation issue not found")

// multicaClient calls the production Multica API with the relay account's
// personal access token. It only creates issues and comments and reads
// comments; it never changes agents, projects or settings.
type multicaClient struct {
	base        string
	token       string
	workspaceID string
	http        *http.Client
}

func newMulticaClient(base, token, workspaceID string) *multicaClient {
	return &multicaClient{base: base, token: token, workspaceID: workspaceID, http: &http.Client{Timeout: 20 * time.Second}}
}

type apiError struct {
	Status int
	Body   string
}

func (e *apiError) Error() string { return fmt.Sprintf("multica api: %d %s", e.Status, e.Body) }

func (c *multicaClient) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-Workspace-ID", c.workspaceID)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 != 2 {
		msg := raw
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return &apiError{Status: resp.StatusCode, Body: string(msg)}
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("multica api: decode %s: %w", path, err)
		}
	}
	return nil
}

type createdIssue struct {
	ID         string `json:"id"`
	Identifier string `json:"identifier"`
}

// CreateConversation creates the per-sender issue. It is assigned to the SMS
// agent but parked in backlog, so creating it starts no run; every message
// arrives as a comment, and the comment is what starts the agent.
func (c *multicaClient) CreateConversation(ctx context.Context, title, description, projectID, agentID string) (createdIssue, error) {
	var out createdIssue
	err := c.do(ctx, http.MethodPost, "/api/issues", map[string]any{
		"title":         title,
		"description":   description,
		"status":        "backlog",
		"priority":      "none",
		"assignee_type": "agent",
		"assignee_id":   agentID,
		"project_id":    projectID,
	}, &out)
	if err == nil && out.ID == "" {
		err = errors.New("multica api: create issue returned no id")
	}
	return out, err
}

type comment struct {
	ID         string  `json:"id"`
	IssueID    string  `json:"issue_id"`
	AuthorType string  `json:"author_type"`
	AuthorID   string  `json:"author_id"`
	Content    string  `json:"content"`
	Type       string  `json:"type"`
	ParentID   *string `json:"parent_id"`
	CreatedAt  string  `json:"created_at"`
}

func (c *multicaClient) AddComment(ctx context.Context, issueID, content string) (comment, error) {
	var out comment
	err := c.do(ctx, http.MethodPost, "/api/issues/"+url.PathEscape(issueID)+"/comments", map[string]any{
		"content": content,
	}, &out)
	var ae *apiError
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return comment{}, errIssueGone
	}
	if err == nil && out.ID == "" {
		err = errors.New("multica api: create comment returned no id")
	}
	return out, err
}

// CommentsSince returns comments created strictly after since, oldest first.
func (c *multicaClient) CommentsSince(ctx context.Context, issueID, since string) ([]comment, error) {
	path := "/api/issues/" + url.PathEscape(issueID) + "/comments"
	if since != "" {
		path += "?since=" + url.QueryEscape(since)
	}
	var out []comment
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	var ae *apiError
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return nil, errIssueGone
	}
	return out, err
}
