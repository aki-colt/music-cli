package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// TrackTag stores normalized multi-dimensional local tags (namespace:value).
type TrackTag struct {
	ent.Schema
}

func (TrackTag) Fields() []ent.Field {
	return []ent.Field{
		field.String("track_id").NotEmpty(),
		field.String("namespace").NotEmpty(),
		field.String("value").NotEmpty(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

func (TrackTag) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("track_id", "namespace", "value").Unique(),
		index.Fields("namespace", "value"),
		index.Fields("track_id"),
	}
}
