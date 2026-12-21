package main
import("context";"net/http";"database/sql")
func applyLayout(w http.ResponseWriter,ctx context.Context,tx *sql.Tx,id int64,actor int,owner bool,in discussionDirectoryInput,child int64)(any,error){
invalid:=func()(any,error){reject(w,400,"invalid_channel_layout");return nil,nil}
caps,err:=discussionCapabilitiesFor(ctx,tx,id,actor,owner)
if err!=nil{return nil,err}
if (len(in.Order)+len(in.Moves)>0&&!caps.has(discussionCapEditTopics))||(len(in.Groups)>0&&!granted(tx,id,actor,"manage_categories")){reject(w,403,"space_permission_required");return nil,nil}
if len(in.Groups)>82||len(in.Order)>50||len(in.Moves)>50{return invalid()}
validGroup:=func(name string)bool{
if name==""{return true}
var n int
if tx.QueryRow("SELECT 1 FROM community_categories WHERE space=? AND title=?",id,name).Scan(&n)==nil{return true}
var topic int64
return tx.QueryRow("SELECT t.id FROM discussion_topics t JOIN discussion_topic_tags g ON g.topic=t.id WHERE t.space=? AND g.tag=? ORDER BY t.id LIMIT 1",id,name).Scan(&topic)==nil && channelVisible(tx,id,topic,actor)
}
groups:=map[string]bool{}
for i,g:=range in.Groups{
if groups[g]||!validGroup(g){return invalid()}
groups[g]=true
if _,err=tx.Exec("INSERT OR REPLACE INTO category_positions VALUES(?,?,?)",id,g,i);err!=nil{return nil,err}
}
seen:=map[int64]bool{}
for i,k:=range in.Order{
if k<0&&child>0{k=child}
var parent int64
if seen[k]||!channelVisible(tx,id,k,actor)||tx.QueryRow("SELECT coalesce((SELECT parent FROM community_channels WHERE topic=?),0)",k).Scan(&parent)!=nil||parent!=0{return invalid()}
seen[k]=true
if _,err=tx.Exec("INSERT OR REPLACE INTO channel_positions VALUES(?,?)",k,i);err!=nil{return nil,err}
}
for _,m:=range in.Moves{
if !seen[m.ID]||!validGroup(m.Tag){return invalid()}
if _,err=tx.Exec("DELETE FROM discussion_topic_tags WHERE topic=?",m.ID);err!=nil{return nil,err}
if m.Tag!=""{if _,err=tx.Exec("INSERT INTO discussion_topic_tags VALUES(?,?)",m.ID,m.Tag);err!=nil{return nil,err}}
}
return obj{"updated":true},nil
}