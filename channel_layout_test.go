package main
import("fmt";"testing")
func TestChannelLayout(t *testing.T){
 f:=newChatActionFixture(t)
 a,_:=f.signup("layoutowner","")
 b,_:=f.signup("layoutguest","")
 var room discussionSpace
 f.request("POST","/v1/spaces",a,obj{"action":"create","title":"Layout"},201,&room)
 f.request("POST","/v1/spaces",b,obj{"action":"join","invite":room.Invite},200,nil)
 path:=fmt.Sprintf("/v1/spaces/metadata/%d",room.ID)
 post:=func(data obj)obj{var x obj;f.request("POST",path,a,data,200,&x);return x}
 post(obj{"action":"category","title":"A"})
 post(obj{"action":"category","title":"B","groups":[]string{"B","A",""}})
 one:=post(obj{"action":"channel","kind":"text","title":"One","tag":"A","order":[]int{-1}})["id"]
 two:=post(obj{"action":"channel","kind":"voice","title":"Two","tag":"B","order":[]any{-1,one}})["id"]
 read:=func()struct{Topics []struct{Title,Tag string}; Categories []struct{Title string}}{
 var x struct{Topics []struct{Title,Tag string}; Categories []struct{Title string}}
 f.request("GET",path,a,nil,200,&x);return x
 }
 x:=read()
 if len(x.Topics)!=2||x.Topics[0].Title!="Two"||x.Categories[0].Title!="B"{t.Fatal(x)}
 move:=obj{"action":"layout","order":[]any{one,two},"moves":[]obj{{"id":one,"tag":"B"}}}
 f.request("POST",path,b,move,403,nil)
 post(move)
 x=read()
 if x.Topics[0].Tag!="B"||x.Topics[0].Title!="One"{t.Fatal(x)}
 f.request("POST",path,a,obj{"action":"layout","order":[]any{two,one,one}},400,nil)
 if read().Topics[0].Title!="One"{t.Fatal("failed reorder was not rolled back")}
 post(obj{"action":"channel","kind":"text","title":"Draft","tag":"B","insert_before":two})
 if read().Topics[1].Title!="Draft"{t.Fatal("draft insertion")}
}