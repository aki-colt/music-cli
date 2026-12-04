package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Track holds a lightweight metadata snapshot of a remote track (never audio).
type Track struct {
	ent.Schema
}

func (Track) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").StorageKey("track_id").NotEmpty().Immutable(),
		field.String("provider").NotEmpty(),
		field.String("title").NotEmpty(),
		field.Text("artists_json").Default("[]"),
		field.Text("album_json").Optional().Nillable(),
		field.Int64("duration_ms").Optional().Nillable(),
		field.String("release_date").Optional().Nillable(),
		field.Time("synced_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

func (Track) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("provider"),
	}
}
