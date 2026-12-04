package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Feedback records user recommendation feedback (accept, skip, reject).
type Feedback struct {
	ent.Schema
}

func (Feedback) Fields() []ent.Field {
	return []ent.Field{
		field.String("track_id").NotEmpty(),
		field.String("action").NotEmpty(),
		field.Text("reason").Default(""),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

func (Feedback) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("action"),
		index.Fields("track_id"),
		index.Fields("created_at"),
	}
}
