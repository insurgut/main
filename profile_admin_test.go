package main

import (
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "net/http/httptest"
 "os"
 "strings"
 "testing"
)

func TestProfileAdminScopeAndPrivacy(t *testing.T) {
 f:=newChatActionFixture(t)
 owner,_:=f.signup("adminsubject","")
 _,_=f.signup("adminother","")
 f.request("PUT","/v1/me/privacy",owner,map[string]string{"about":"private text","avatar":"nobody","presence":"everyone"},200,nil)
 var publicID, otherID string
 if err:=f.s.db.QueryRow("SELECT i.public_id FROM public_profile_ids i JOIN profiles p ON p.id=i.profile_id WHERE p.owner='adminsubject'").Scan(&publicID);err!=nil{t.Fatal(err)}
 if err:=f.s.db.QueryRow("SELECT i.public_id FROM public_profile_ids i JOIN profiles p ON p.id=i.profile_id WHERE p.owner='adminother'").Scan(&otherID);err!=nil{t.Fatal(err)}
 token:=base64.RawURLEncoding.EncodeToString(make([]byte,32))
 sum:=sha256.Sum256([]byte(token))
 t.Setenv("YECHAT_PROFILE_ADMIN_SHA256","")
 t.Setenv("YECHAT_PROFILE_ADMIN_IDS",publicID)
 handler:=f.s.routes()
 call:=func(method,id,key,reason,body string,want int)string{
  req:=httptest.NewRequest(method,"https://"+f.s.domain+"/admin/v1/profiles/"+id,strings.NewReader(body))
  if key!=""{req.Header.Set("Authorization","Bearer "+key)}
  if reason!=""{req.Header.Set("X-Admin-Reason",reason)}
  rec:=httptest.NewRecorder()
  handler.ServeHTTP(rec,req)
  if rec.Code!=want{t.Fatalf("%s %d expected %d: %s",method,rec.Code,want,rec.Body.String())}
  return rec.Body.String()
 }
 call("GET",publicID,token,"test review","",404)
 t.Setenv("YECHAT_PROFILE_ADMIN_SHA256",hex.EncodeToString(sum[:]))
 call("GET",publicID,"","test review","",404)
 call("GET",otherID,token,"test review","",404)
 call("GET",publicID,token,"","",400)
 out:=call("GET",publicID,token,"test review","",200)
 if strings.Contains(out,"private text")||strings.Contains(out,"adminsubject")||strings.Contains(out,"secret") {t.Fatalf("private content in admin response: %s",out)}
 call("PATCH",publicID,token,"test privacy","{\"avatar\":\"everyone\"}",403)
 call("PATCH",publicID,token,"test profile","{\"nickname\":\"Safe name\",\"presence\":\"nobody\",\"allow_new_chats\":false}",200)
 call("PATCH",publicID,token,"test privacy","{\"allow_new_chats\":true}",403)
 call("PATCH",publicID,token,"test invalid","{\"password\":\"x\"}",400)
 var nick,presence string
 if err:=f.s.db.QueryRow("SELECT d.nickname,p.presence FROM profile_details d JOIN profile_privacy p ON p.owner=d.owner WHERE d.owner='adminsubject'").Scan(&nick,&presence);err!=nil||nick!="Safe name"||presence!="nobody"{t.Fatalf("profile patch failed: %s %s %v",nick,presence,err)}
 var total int
 if err:=f.s.db.QueryRow("SELECT COUNT(*) FROM profile_admin_audit").Scan(&total);err!=nil||total!=2{t.Fatalf("audit expected two successful operations: %d %v",total,err)}
 t.Setenv("YECHAT_PROFILE_ADMIN_SHA256","")
 call("GET",publicID,token,"revoked","",404)
}

func TestProfileAdminEmbeddedDeploymentScope(t *testing.T) {
 t.Setenv("YECHAT_PROFILE_ADMIN_SHA256","")
 t.Setenv("YECHAT_PROFILE_ADMIN_IDS","")
 if err:=os.Unsetenv("YECHAT_PROFILE_ADMIN_SHA256");err!=nil{t.Fatal(err)}
 if err:=os.Unsetenv("YECHAT_PROFILE_ADMIN_IDS");err!=nil{t.Fatal(err)}
 digest,ids:=profileAdminConfig()
 raw,err:=hex.DecodeString(digest)
 if err!=nil||len(raw)!=32||ids!="CNS52"||!profileAdminAllowedID("CNS52")||profileAdminAllowedID("XYZ12"){t.Fatal("invalid deployed scope")}
 t.Setenv("YECHAT_PROFILE_ADMIN_IDS","")
 if profileAdminAllowedID("CNS52"){t.Fatal("empty environment must disable embedded scope")}
}
