package main
import ("testing";"strings")
func TestDirectYeLinks(t *testing.T) {
 f:=newChatActionFixture(t)
 f.signup("linkowner","")
 f.request("GET","/linkowner","",nil,200,nil)
 f.request("GET","/missingaccount","",nil,404,nil)
 if strings.Contains(landingPage,"intent:") || strings.Contains(landingPage,"package=") {t.Fatal("store fallback")}
 for path,want:=range map[string]string{
 "profile/345/abc":"yechat://profile/345/abc",
 "i/club":"yechat://server/club",
 "i/~aaaaaaaaaaaaaaaaaaaaaaaa":"yechat://server/aaaaaaaaaaaaaaaaaaaaaaaa",
 "i/4H4sdfxCw09Fx_AxeqKn-QV7":"yechat://invite/4H4sdfxCw09Fx_AxeqKn-QV7",
 "invite/4H4sdfxCw09Fx_AxeqKn-QV7":"yechat://invite/4H4sdfxCw09Fx_AxeqKn-QV7",
 } {if appTarget(path)!=want { t.Fatal(path) }}
}
