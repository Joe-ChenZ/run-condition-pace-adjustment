package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

type ntfyClient struct {
	baseURL string
	topic   string
	http    *http.Client
}

func (n *ntfyClient) Notify(ctx context.Context, title, msg string) error {
	body := strings.NewReader(msg)
	full_url := n.baseURL + "/" + n.topic
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, full_url, body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}

	req.Header.Set("Title", title)
	resp, err := n.http.Do(req)
	if err != nil {
		return fmt.Errorf("get request %s: %w", full_url, err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("get %s: status %s", full_url, resp.Status)
	}

	return nil
}
