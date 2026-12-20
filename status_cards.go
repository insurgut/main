package main
import ("bytes";"encoding/base64";"image/jpeg";"strings")
type statusCard struct {
 Text string `json:"text"`
 Photo string `json:"photo,omitempty"`
}
func validStatusCards(cards map[string]statusCard) bool {
 if len(cards)!=3{return false}
 for _,k:=range []string{"online","offline","dnd"} {
  c,ok:=cards[k]
  if !ok || !validCardStatus(c.Text,k){return false}
  c.Text=strings.TrimSpace(c.Text)
  if c.Photo!="" {
   if len(c.Photo)>16384{return false}
   b,e:=base64.StdEncoding.DecodeString(c.Photo)
   if e!=nil{return false}
   cfg,e:=jpeg.DecodeConfig(bytes.NewReader(b))
   if e!=nil||cfg.Width!=80||cfg.Height!=80{return false}
   img,e:=jpeg.Decode(bytes.NewReader(b));if e!=nil{return false}
   var out bytes.Buffer
   if jpeg.Encode(&out,img,&jpeg.Options{Quality:86})!=nil{return false}
   c.Photo=base64.StdEncoding.EncodeToString(out.Bytes())
  }
  cards[k]=c
 }
 return true
}
