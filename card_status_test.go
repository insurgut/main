package main
import "testing"
func TestCardStatusAndLinks(t *testing.T) {
 if !validCardStatus("На работе", "dnd") || validCardStatus("x\ny","online") || validCardStatus("x","bad") {t.Fatal("validation")}
 for _,p := range []string{"/lisurgut","/i/club","/i/4H4sdfxCw09Fx_AxeqKn-QV7","/profile/345/abc"} { if !appPath.MatchString(p){t.Fatal(p)} }
}
