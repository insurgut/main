package main
import ("bytes";"encoding/base64";"image";"image/jpeg";"testing")
func TestStatusCards(t *testing.T){
 f:=newChatActionFixture(t)
 a,_:=f.signup("cardtesta","")
 b,_:=f.signup("cardtestb","")
 var buf bytes.Buffer
 jpeg.Encode(&buf,image.NewRGBA(image.Rect(0,0,80,80)),nil)
 cards:=obj{"online":obj{"text":"Здесь"},"offline":obj{"text":"Ушёл"},"dnd":obj{"text":"Занят","photo":base64.StdEncoding.EncodeToString(buf.Bytes())}}
 f.request("PUT","/v1/me/privacy",a,obj{"status":"everyone"},200,nil)
 f.request("PUT","/v1/me/status",a,obj{"mode":"cards","icon":"dnd","cards":cards},200,nil)
 var mine,other,hidden obj
 f.request("GET","/v1/me",a,nil,200,&mine)
 if mine["status_cards"]==nil||mine["status_mode"]!="dnd"{t.Fatal("missing cards")}
 f.request("GET","/v1/users/cardtesta",b,nil,200,&other)
 if other["status_cards"]!=nil||other["status_photo"]==nil||other["status_text"]!="Занят"{t.Fatal("wrong public card")}
 f.request("PUT","/v1/me/privacy",a,obj{"status":"nobody"},200,nil)
 f.request("GET","/v1/users/cardtesta",b,nil,200,&hidden)
 if hidden["status_photo"]!=nil||hidden["status_cards"]!=nil||hidden["status_emoji"]!=nil{t.Fatal("hidden card")}
 cards["online"]=obj{"photo":"bad"}
 f.request("PUT","/v1/me/status",a,obj{"mode":"cards","icon":"online","cards":cards},400,nil)
}
