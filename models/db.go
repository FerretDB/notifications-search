package models

import (
	"context"
	"slices"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// DB wraps FerretDB database connections.
type DB struct {
	client        *mongo.Client
	db            *mongo.Database
	notifications *mongo.Collection
}

// NewDB creates a new [*DB].
func NewDB(uri string, dimensions int) (*DB, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		return nil, err
	}

	db := client.Database("github")
	notifications := db.Collection("notifications")

	c, err := notifications.Indexes().List(context.Background())
	if err != nil {
		return nil, err
	}

	var indexes []bson.M
	if err = c.All(context.Background(), &indexes); err != nil {
		return nil, err
	}

	if !slices.ContainsFunc(indexes, func(index bson.M) bool { return index["name"] == "notifications_vec" }) {
		err = db.RunCommand(context.Background(), bson.D{
			{"createIndexes", "notifications"},
			{"indexes", bson.A{bson.D{
				{"key", bson.D{{"title_vec", "cosmosSearch"}}},
				{"name", "notifications_vec"},
				{"cosmosSearchOptions", bson.D{
					{"kind", "vector-hnsw"},
					{"m", 5},
					{"efConstruction", 10},
					{"similarity", "COS"},
					{"dimensions", dimensions},
				}},
			}}},
		}).Err()
		if err != nil {
			return nil, err
		}
	}

	return &DB{
		client:        client,
		db:            db,
		notifications: notifications,
	}, nil
}

// Close closes all database connections.
func (db *DB) Close() {
	db.client.Disconnect(context.Background())
}

// Save inserts or updates notifications in the database.
func (db *DB) Save(ctx context.Context, ns ...Notification) error {
	if len(ns) == 0 {
		return nil
	}

	models := make([]mongo.WriteModel, len(ns))
	for i, n := range ns {
		models[i] = mongo.NewReplaceOneModel().
			SetFilter(bson.M{"_id": n.ID}).
			SetReplacement(n).
			SetUpsert(true)
	}

	_, err := db.notifications.BulkWrite(ctx, models)
	return err
}

// VectorSearch performs a vector search for notifications based on the given title vector.
func (db *DB) VectorSearch(ctx context.Context, titleVec []float64) ([]VectorSearchResult, error) {
	cursor, err := db.notifications.Aggregate(ctx, bson.A{bson.D{
		{"$search", bson.D{
			{"cosmosSearch", bson.D{
				{"vector", titleVec},
				{"k", 10},
				{"path", "title_vec"},
				{"efSearch", 10},
			}},
		}},
	}})
	if err != nil {
		return nil, err
	}

	var results []VectorSearchResult
	if err = cursor.All(ctx, &results); err != nil {
		return nil, err
	}

	return results, nil
}
