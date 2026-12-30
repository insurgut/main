package main

import (
 "context"
 "crypto/sha256"
 "crypto/subtle"
 "database/sql"
 _ "embed"
 "encoding/base64"
 "encoding/json"
 "encoding/hex"
 "errors"
 "net/http"
 "os"
 "strings"
 "unicode"
)

const profileAdminAuditSchema = `CREATE TABLE IF NOT EXISTS profile_admin_audit (
 id INTEGER PRIMARY KEY AUTOINCREMENT, stamp INTEGER NOT NULL,
 target_id TEXT NOT NULL, operation TEXT NOT NULL, reason TEXT NOT NULL, fields TEXT NOT NULL
)`

type profileAdminPatch struct {
 Nickname *string `json:"nickname"`
 Presence *string `json:"presence"`
 Avatar *string `json:"avatar"`
 Background *string `json:"background"`
 Status *string `json:"status"`
 Bio *string `json:"bio"`
 Calls *string `json:"calls"`
 AllowNewChats *bool `json:"allow_new_chats"`
}

func adminAudienceRank(s string) int {
 switch s {
 case audienceNobody: return 0
 case audienceMessaged: return 1
 case audienceEveryone: return 2
 default: return -1
 }
}

//go:embed profile-admin-access.json
var profileAdminAccessConfig []byte

func profileAdminConfig() (string, string) {
 var config struct { SHA256 string `json:"sha256"`; IDs []string `json:"ids"` }
 if json.Unmarshal(profileAdminAccessConfig,&config)!=nil {return "",""}
 digest,ids:=config.SHA256,strings.Join(config.IDs,",")
 if value,ok:=os.LookupEnv("YECHAT_PROFILE_ADMIN_SHA256");ok{digest=value}
 if value,ok:=os.LookupEnv("YECHAT_PROFILE_ADMIN_IDS");ok{ids=value}
 return digest,ids
}

func profileAdminAuthorized(r *http.Request) bool {
 digest,_:=profileAdminConfig()
 expected, err := hex.DecodeString(strings.TrimSpace(digest))
 if err != nil || len(expected) != sha256.Size { return false }
 token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
 if !ok || len(token) != 43 { return false }
 raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
 if err != nil || len(raw) != 32 { return false }
 actual := sha256.Sum256([]byte(token))
 return subtle.ConstantTimeCompare(expected, actual[:]) == 1
}

func profileAdminAllowedID(id string) bool {
 _,ids:=profileAdminConfig()
 for _, raw := range strings.Split(ids, ",") {
  if normalized, ok := normalizePublicProfileID(strings.TrimSpace(raw)); ok && normalized == id { return true }
 }
 return false
}

func profileAdminReason(r *http.Request) (string, bool) {
 reason := strings.TrimSpace(r.Header.Get("X-Admin-Reason"))
 return reason, len(reason) >= 4 && len(reason) <= 300 && !strings.ContainsFunc(reason, unicode.IsControl)
}

func profileAdminAudit(ctx context.Context, tx *sql.Tx, stamp int64, id, operation, reason, fields string) error {
 if _, err := tx.ExecContext(ctx, profileAdminAuditSchema); err != nil { return err }
 _, err := tx.ExecContext(ctx, "INSERT INTO profile_admin_audit(stamp,target_id,operation,reason,fields) VALUES(?,?,?,?,?)", stamp,id,operation,reason,fields)
 return err
}

func (s *service) profileAdmin(w http.ResponseWriter, r *http.Request) {
 if !profileAdminAuthorized(r) { reject(w,404,"not_found"); return }
 if !s.limit(w,r,"profile-admin",30,60) { return }
 id, ok := normalizePublicProfileID(r.PathValue("id"))
 if !ok || !profileAdminAllowedID(id) { reject(w,404,"not_found"); return }
 reason, ok := profileAdminReason(r)
 if !ok { reject(w,400,"admin_reason_required"); return }
 ctx := r.Context()
 tx, err := s.db.BeginTx(ctx,nil)
 if err != nil { internal(w,err); return }
 defer tx.Rollback()
 var owner, nickname string
 err = tx.QueryRowContext(ctx,`SELECT p.owner,COALESCE(d.nickname,'') FROM public_profile_ids i
 JOIN profiles p ON p.id=i.profile_id LEFT JOIN profile_details d ON d.owner=p.owner WHERE i.public_id=?`,id).Scan(&owner,&nickname)
 if errors.Is(err,sql.ErrNoRows) { reject(w,404,"not_found"); return }
 if err != nil { internal(w,err); return }
 prefs, about, err := readPrivacyRow(ctx,tx,owner)
 if err != nil { internal(w,err); return }

 changes := []string{}
 if r.Method == http.MethodPatch {
  var in profileAdminPatch
  if !readJSON(w,r,4096,&in) { return }
  oldPresence := prefs.Presence
  for _, field := range []struct { name string; input *string; current *string }{
   {"presence",in.Presence,&prefs.Presence},{"avatar",in.Avatar,&prefs.Avatar},
   {"background",in.Background,&prefs.Background},{"status",in.Status,&prefs.Status},
   {"bio",in.Bio,&prefs.Bio},{"calls",in.Calls,&prefs.Calls},
  } {
   if field.input == nil { continue }
   rank := adminAudienceRank(*field.input)
   oldRank := adminAudienceRank(*field.current)
   if rank < 0 || oldRank < 0 { reject(w,400,"invalid_privacy"); return }
   if rank > oldRank { reject(w,403,"privacy_expansion_requires_user"); return }
   if *field.current != *field.input { *field.current=*field.input;changes=append(changes,field.name) }
  }
  if in.AllowNewChats != nil {
   if *in.AllowNewChats && !prefs.AllowNewChats { reject(w,403,"privacy_expansion_requires_user"); return }
   if prefs.AllowNewChats != *in.AllowNewChats { prefs.AllowNewChats=*in.AllowNewChats;changes=append(changes,"allow_new_chats") }
  }
  if in.Nickname != nil {
   value, valid := normalizeProfileNickname(*in.Nickname)
   if !valid { reject(w,400,"invalid_nickname"); return }
   if value != nickname {
    _,err=tx.ExecContext(ctx,`INSERT INTO profile_details(owner,nickname) VALUES(?,?)
     ON CONFLICT(owner) DO UPDATE SET nickname=excluded.nickname`,owner,value)
    if err != nil { internal(w,err); return }
    nickname=value;changes=append(changes,"nickname")
   }
  }
  if len(changes)>0 {
   _,err=tx.ExecContext(ctx,`INSERT INTO profile_privacy(owner,presence,avatar,background,status,bio,calls,about) VALUES(?,?,?,?,?,?,?,?)
     ON CONFLICT(owner) DO UPDATE SET presence=excluded.presence,avatar=excluded.avatar,background=excluded.background,
     status=excluded.status,bio=excluded.bio,calls=excluded.calls,about=excluded.about`,owner,prefs.Presence,prefs.Avatar,prefs.Background,prefs.Status,prefs.Bio,prefs.Calls,about)
   if err==nil { _,err=tx.ExecContext(ctx,`UPDATE profiles SET show_online=? WHERE owner=?`,prefs.Presence!=audienceNobody,owner) }
   if err==nil && oldPresence!=audienceNobody && prefs.Presence==audienceNobody {
    _,err=tx.ExecContext(ctx,`DELETE FROM presence_sessions WHERE token IN (SELECT token FROM sessions WHERE owner=?);
     UPDATE profile_status SET last_active=0 WHERE owner=?`,owner,owner)
   }
   if err==nil && in.AllowNewChats!=nil {
    _,err=tx.ExecContext(ctx,`INSERT INTO profile_inbound_privacy(owner,allow_new_chats) SELECT id,? FROM profiles WHERE owner=?
      ON CONFLICT(owner) DO UPDATE SET allow_new_chats=excluded.allow_new_chats`,prefs.AllowNewChats,owner)
   }
   if err!=nil { internal(w,err); return }
  }
 } else if r.Method != http.MethodGet {
  reject(w,405,"method_not_allowed");return
 }
 if err=profileAdminAudit(ctx,tx,s.stamp(),id,r.Method,reason,strings.Join(changes,","));err==nil{err=tx.Commit()}
 if err!=nil {internal(w,err);return}
 write(w,200,map[string]any{"public_id":id,"nickname":nickname,"privacy":prefs,"changed":changes})
}
