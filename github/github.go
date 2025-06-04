package github

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/FerretDB/gh"
)

// Notification represents a GitHub notification.
type Notification struct {
	ID         string    `json:"id"`
	Unread     bool      `json:"unread"`
	Reason     string    `json:"reason"`
	UpdatedAt  time.Time `json:"updated_at"`
	LastReadAt time.Time `json:"last_read_at"`

	Subject struct {
		Title            string `json:"title"`
		URL              string `json:"url"`
		LatestCommentURL string `json:"latest_comment_url"`
		Type             string `json:"type"`
	} `json:"subject"`

	Repository struct {
		ID       int    `json:"id"`
		NodeID   string `json:"node_id"`
		FullName string `json:"full_name"`
	} `json:"repository"`
}

// Client is a simple GitHub API client for fetching notifications.
// See https://docs.github.com/en/rest/activity/notifications?apiVersion=2022-11-28.
//
// It does not use github.com/google/go-github library mostly because implementing
// polling and conditional requests with it is just too painful.
// See https://github.com/google/go-github/issues/242, etc.
type Client struct {
	c     *http.Client
	token string
	l     *slog.Logger
}

// NewClient creates a new GitHub API client.
func NewClient(token string, l *slog.Logger) (*Client, error) {
	c := &Client{
		c: &http.Client{
			Transport: gh.NewTransport(http.DefaultTransport, gh.SLogPrintf(l)),
		},
		token: token,
		l:     l,
	}

	resp, err := c.fetch(context.Background(), "rate_limit", nil)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	return c, nil
}

// sleepCtx sleeps for d duration or until ctx is done.
func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// fetch performs a GET request to the GitHub API with the given path and headers.
func (c *Client) fetch(ctx context.Context, path string, headers http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/"+path, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "token "+c.token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	for k, vs := range headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}

	sleepCtx(ctx, time.Second)

	return c.c.Do(req)
}

// getPage fetches a page of notifications from the GitHub API.
func (c *Client) getPage(ctx context.Context, path string, headers http.Header) ([]Notification, *http.Response, error) {
	resp, err := c.fetch(ctx, path, headers)
	if err != nil {
		return nil, nil, err
	}

	defer resp.Body.Close()

	if resp.StatusCode == 304 {
		return nil, resp, nil
	}

	if resp.StatusCode != 200 {
		return nil, resp, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	var res []Notification
	err = json.NewDecoder(resp.Body).Decode(&res)
	return res, resp, err
}

// getRange fetches all notifications updated in exclusive range (since, before).
func (c *Client) getRange(ctx context.Context, since, before time.Time) ([]Notification, error) {
	const perPage = 50
	basePath := fmt.Sprintf(
		"notifications?all=true&per_page=%d&since=%s&before=%s",
		perPage, since.Format("2006-01-02T15:04:05Z"), before.Format("2006-01-02T15:04:05Z"),
	)

	var res []Notification

	page := 1
	for {
		path := basePath + fmt.Sprintf("&page=%d", page)

		ns, _, err := c.getPage(ctx, path, nil)
		if err != nil {
			return nil, err
		}

		res = append(res, ns...)

		if len(ns) < perPage {
			return res, nil
		}

		page++
	}
}

// getRecent fetches recent notifications since the given time.
func (c *Client) getRecent(ctx context.Context, since time.Time) ([]Notification, time.Duration, error) {
	const perPage = 50
	basePath := fmt.Sprintf(
		"notifications?all=true&per_page=%d&since=%s",
		perPage, since.Format("2006-01-02T15:04:05Z"),
	)

	headers := http.Header{
		"If-Modified-Since": []string{since.Format(http.TimeFormat)},
	}

	var res []Notification

	page := 1
	for {
		path := basePath + fmt.Sprintf("&page=%d", page)

		ns, resp, err := c.getPage(ctx, path, headers)
		if err != nil {
			return nil, time.Minute, err
		}

		res = append(res, ns...)

		if len(ns) < perPage {
			d, _ := strconv.Atoi(resp.Header.Get("X-Poll-Interval"))
			return res, time.Duration(cmp.Or(d, 60)) * time.Second, nil
		}

		page++
	}
}

// Run starts polling for notifications since the given time.
// It exits when the context is done, closing the channel.
func (c *Client) Run(ctx context.Context, since time.Time, ch chan<- []Notification) {
	since = since.Truncate(time.Minute).UTC()

	defer close(ch)

	for ctx.Err() == nil {
		before := since.Add(24 * time.Hour)
		if before.After(time.Now()) {
			break
		}

		res, err := c.getRange(ctx, since, before)

		if len(res) > 0 {
			ch <- res
		}

		delay := time.Second
		if err == nil {
			since = before.Add(-time.Second)
			c.l.InfoContext(
				ctx, "Waiting",
				slog.Int("n", len(res)), slog.Time("since", since), slog.Duration("delay", delay),
			)
		} else {
			delay = time.Minute
			c.l.ErrorContext(
				ctx, "Error fetching range",
				slog.String("err", err.Error()),
				slog.Int("n", len(res)), slog.Time("since", since), slog.Duration("delay", delay),
			)
		}

		sleepCtx(ctx, delay)
	}

	for ctx.Err() == nil {
		res, delay, err := c.getRecent(ctx, since)

		if len(res) > 0 {
			ch <- res
		}

		if err == nil {
			if len(res) > 0 {
				since = res[0].UpdatedAt.Truncate(time.Second).Add(-time.Second).UTC()
			}

			c.l.InfoContext(
				ctx, "Polling recent",
				slog.Int("n", len(res)), slog.Time("since", since), slog.Duration("delay", delay),
			)
		} else {
			c.l.ErrorContext(
				ctx, "Error fetching recent",
				slog.String("err", err.Error()),
				slog.Int("n", len(res)), slog.Time("since", since), slog.Duration("delay", delay),
			)
		}

		sleepCtx(ctx, delay)
	}
}
