package models

import (
	"time"

	"github.com/FerretDB/notifications-search/github"
)

// Notification represents a GitHub notification stored in the database.
type Notification struct {
	ID         string    `bson:"_id"`
	Unread     bool      `bson:"unread"`
	Repo       string    `bson:"repo"`
	Reason     string    `bson:"reason"`
	UpdatedAt  time.Time `bson:"updated_at"`
	LastReadAt time.Time `bson:"last_read_at"`
	Type       string    `bson:"type"`
	URL        string    `bson:"url"`
	Title      string    `bson:"title"`
	TitleVec   []float64 `bson:"title_vec"`
}

// MakeNotification converts a GitHub notification to a database notification.
func MakeNotification(n *github.Notification) *Notification {
	return &Notification{
		ID:         n.ID,
		Unread:     n.Unread,
		Repo:       n.Repository.FullName,
		Reason:     n.Reason,
		UpdatedAt:  n.UpdatedAt,
		LastReadAt: n.LastReadAt,
		Type:       n.Subject.Type,
		URL:        n.Subject.URL,
		Title:      n.Subject.Title,
	}
}

// VectorSearchResult represents [DB.VectorSearch] result.
type VectorSearchResult struct {
	Notification `bson:",inline"`
	CosmosMeta   struct {
		Score float64 `bson:"score"`
	} `bson:"__cosmos_meta__"`
}
