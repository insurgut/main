package main
import "testing"
func TestCardStatusAndLinks(t *testing.T) {
 if !validCardStatus("На работе", "dnd") || validCardStatus("x\ny","online") || validCardStatus("x","bad") {t.Fatal("validation")}
 for _,p := range []string{"/lisurgut","/i/club","/i/4H4sdfxCw09Fx_AxeqKn-QV7","/profile/345/abc"} { if !appPath.MatchString(p){t.Fatal(p)} }
}

func TestCardAudience(t *testing.T) {
 f := newChatActionFixture(t)
 a,_ := f.signup("cardowner","")
 b,_ := f.signup("cardviewer","")
 f.request("PUT","/v1/me/privacy",a,obj{"status":"everyone"},200,nil)
 f.request("PUT","/v1/me/status",a,obj{"mode":"card","text":"На работе","icon":"dnd"},200,nil)
 var public obj
 f.request("GET","/v1/users/cardowner",b,nil,200,&public)
 if public["status_text"]!="На работе" || public["status_icon"]!="dnd" { t.Fatal("missing card fields") }
 f.request("PUT","/v1/me/privacy",a,obj{"status":"nobody"},200,nil)
 var hidden obj
 f.request("GET","/v1/users/cardowner",b,nil,200,&hidden)
 if hidden["status_text"]!=nil || hidden["status_icon"]!=nil || hidden["status_emoji"]!=nil { t.Fatal("status disclosed") }
}

func TestCardUpdateKeepsIcon(t *testing.T) {
 f := newChatActionFixture(t)
 a,_ := f.signup("statusowner","")
 for _,line := range []string{"Работаю","На обеде",""} {
  f.request("PUT","/v1/me/status",a,obj{"mode":"card","text":line,"icon":"offline"},200,nil)
  var own obj
  f.request("GET","/v1/me",a,nil,200,&own)
  if own["status_icon"]!="offline" || (line!="" && own["status_text"]!=line) {t.Fatal("status mismatch")}
 }
}
