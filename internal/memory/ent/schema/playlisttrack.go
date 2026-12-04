package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PlaylistTrack maps a remote playlist (or logical likes list) to synced tracks.
type PlaylistTrack struct {
	ent.Schema
}

func (PlaylistTrack) Fields() []ent.Field {
	return []ent.Field{
		field.String("playlist_id").NotEmpty(),
		field.String("track_id").NotEmpty(),
		field.Int("position").Default(0),
		field.Time("synced_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

func (PlaylistTrack) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("playlist_id", "track_id").Unique(),
		index.Fields("playlist_id", "position"),
		index.Fields("track_id"),
	}
}
