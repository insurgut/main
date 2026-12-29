package main

import (
	"database/sql"
	"errors"
	"net/http"
)

const storyActivitySchema = `
CREATE TABLE IF NOT EXISTS story_activity (
 story INTEGER NOT NULL REFERENCES stories(id) ON DELETE CASCADE,
 actor INTEGER NOT NULL REFERENCES profiles(id),
 reaction TEXT NOT NULL DEFAULT '' CHECK(reaction IN ('', '👍', '❤️', '😂', '🔥', '😢', '👎')),
 PRIMARY KEY(story,actor)
);
`

// Never project an actor ID to an API response. The reader gets only their own
// choices; the author gets anonymous counts, never timestamps or a viewer list.
const storyActivityFields = `,
 CASE WHEN st.owner=me.id THEN 1 ELSE EXISTS(
  SELECT 1 FROM story_activity a WHERE a.story=st.id AND a.actor=me.id) END,
 COALESCE((SELECT a.reaction FROM story_activity a WHERE a.story=st.id AND a.actor=me.id),''),
 CASE WHEN st.owner=me.id THEN (SELECT COUNT(*) FROM story_activity a WHERE a.story=st.id) END,
 CASE WHEN st.owner=me.id THEN (SELECT COUNT(*) FROM story_activity a WHERE a.story=st.id AND a.reaction<>'') END`

func validStoryReaction(value string) bool {
	switch value {
	case "", "👍", "❤️", "😂", "🔥", "😢", "👎":
		return true
	default:
		return false
	}
}

func (s *service) changeStoryActivity(w http.ResponseWriter, r *http.Request) {
	id, ok := storyID(w, r)
	if !ok {
		return
	}
	actor := active(r).owner
	if !s.limit(w, r, "story-activity:"+actor, 180, 60) {
		return
	}
	var in struct {
		OwnerID int     `json:"owner_id"`
		OwnerPublicID string `json:"owner_public_id"`
		Action  string  `json:"action"`
		Emoji   *string `json:"emoji"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
    publicID, validPublic := normalizePublicProfileID(in.OwnerPublicID)
    if (in.OwnerPublicID!="" && !validPublic) ||
        (in.OwnerID!=0 && (in.OwnerID<100 || in.OwnerID>maxInternalProfileID)) ||
        (in.OwnerID==0 && !validPublic) {
        reject(w,400,"invalid_story_activity")
        return
    }
	var emoji, conflict string
	switch {
	case in.Action == "view" && in.Emoji == nil:
		conflict = ` ON CONFLICT(story,actor) DO NOTHING`
	case in.Action == "reaction" && in.Emoji != nil && validStoryReaction(*in.Emoji):
		emoji = *in.Emoji
		conflict = ` ON CONFLICT(story,actor) DO UPDATE SET reaction=excluded.reaction`
	default:
		reject(w, http.StatusBadRequest, "invalid_story_activity")
		return
	}
	ctx, now := r.Context(), s.stamp()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback()

	// Authorization and mutation use the same transaction and the same story
	// visibility predicate as metadata/media. Unauthorized IDs look absent.
    query := `SELECT st.owner=me.id`+storyFrom+` AND st.id=?`
    args := []any{actor,now,id}
    if in.OwnerID!=0 {query+=` AND st.owner=?`;args=append(args,in.OwnerID)}
    if validPublic {query+=` AND st.owner=(SELECT profile_id FROM public_profile_ids WHERE public_id=?)`;args=append(args,publicID)}
    row := tx.QueryRowContext(ctx,query,args...)
	var own bool
	if err = row.Scan(&own); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			reject(w, 404, "story_unavailable")
			return
		}
		internal(w, err)
		return
	}
	if own && in.Action == "reaction" {
		reject(w, http.StatusForbidden, "story_self_reaction")
		return
	}
	if !own {
		_, err = tx.ExecContext(ctx, `INSERT INTO story_activity(story,actor,reaction)
SELECT st.id, me.id, ?`+storyFrom+` AND st.id=?`+conflict, emoji, actor, now, id)
		if err != nil {
			internal(w, err)
			return
		}
	}
	updated, err := s.scanStory(tx.QueryRowContext(ctx, `SELECT `+storyFields+storyFrom+` AND st.id=?`, actor, now, id))
	if err != nil {
		internal(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		internal(w, err)
		return
	}
	write(w, http.StatusOK, updated)
}
