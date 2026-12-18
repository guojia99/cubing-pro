package formulaforum_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestPersonalFormulaLifecycle(t *testing.T) {
	f := newForumFixture(t, "333", "PLL", "set", "group", "case")
	const path = "/user/formula-library"
	const key = path + "/1715d4a7-98f2-44dc-8835-5c3389d35bca"
	const quota = "/admin/users/1/formula-quota"
	const secret = "仅自己可见"
	put := func(note, rev string, want int) map[string]any {
		return f.request("PUT", key, f.alice, fmt.Sprintf(`{"data":{"title":"测试","cube":"333","setup":"","tags":[],"solutions":["U R"],"notes":%q},"revision":%q}`, note, rev), want)
	}
	f.request("PUT", quota, f.bob, `{"total":0}`, 401)
	f.request("GET", quota, f.alice, "", 401)
	f.request("PUT", quota, f.admin, `{"total":-1}`, 400)
	empty := f.request("GET", path, f.alice, "", 200)
	if empty["usage"].(map[string]any)["total"] != float64(10<<20) {
		t.Fatal(empty)
	}
	saved := put(secret, "", 200)
	item := saved["item"].(map[string]any)
	rev := item["revision"].(string)
	used := int(saved["usage"].(map[string]any)["used"].(float64))
	if used != len(`{"title":"测试","cube":"333","setup":"","tags":[],"solutions":["U R"],"notes":"仅自己可见"}`) {
		t.Fatal(saved)
	}
	put(secret, "", 200)
	put("conflict", "", 409)
	if len(f.request("GET", path, f.bob, "", 200)["items"].([]any)) != 0 {
		t.Fatal("cross-owner read")
	}
	f.request("PUT", quota, f.admin, fmt.Sprintf(`{"total":%d}`, used+3), 200)
	bigger := put(secret+"啊", rev, 200)
	put("stale", rev, 409)
	rev = bigger["item"].(map[string]any)["revision"].(string)
	put(secret+"啊!", rev, 409)
	f.request("PUT", quota, f.admin, `{"total":0}`, 200)
	small := put(secret, rev, 200)
	rev = small["item"].(map[string]any)["revision"].(string)
	put(secret+"!", rev, 409)
	published := f.request("POST", key+"/publish", f.alice, fmt.Sprintf(`{"revision":%q}`, rev), 200)["id"].(string)
	shared := "/user/shared-formulas/" + published
	for range 2 {
		f.request("PUT", shared+"/vote", f.bob, "", 200)
		f.request("PUT", shared+"/favorite", f.bob, "", 200)
	}
	public := f.request("GET", "/public/shared-formulas/"+published, "", "", 200)["items"].([]any)[0].(map[string]any)
	raw, _ := json.Marshal(public)
	if strings.Contains(string(raw), secret) || strings.Contains(string(raw), "notes") || public["votes"] != float64(1) {
		t.Fatal(public)
	}
	target := "/formula-forum/targets/shared/" + published + "/comments"
	parent := f.post(target, f.alice, "setup", 0)
	f.post(target, f.bob, "reply", parent)
	if f.request("GET", notices, f.alice, "", 200)["unread"] != float64(1) {
		t.Fatal("missing reply")
	}
	f.request("DELETE", shared, f.bob, "", 404)
	f.request("DELETE", shared, f.alice, "", 200)
	f.request("GET", "/public"+target, "", "", 404)
	f.request("POST", "/user"+target, f.bob, `{"body":"hidden"}`, 404)
	f.request("DELETE", key+"?revision="+rev, f.bob, "", 404)
	other := f.request("POST", key+"/publish", f.alice, fmt.Sprintf(`{"revision":%q}`, rev), 200)["id"].(string)
	f.request("DELETE", "/admin/shared-formulas/"+other, f.admin, "", 200)
	f.request("GET", "/public/shared-formulas/"+other, "", "", 404)
	if f.request("GET", notices, f.alice, "", 200)["unread"] != float64(0) {
		t.Fatal("hidden notification")
	}
	reaction := f.request("GET", "/user/shared-formulas/reactions", f.bob, "", 200)
	raw, _ = json.Marshal(reaction)
	if len(reaction["favorites"].([]any)) != 1 || strings.Contains(string(raw), secret) {
		t.Fatal(reaction)
	}
	f.request("DELETE", key+"?revision="+rev, f.alice, "", 200)
	if f.request("GET", quota, f.admin, "", 200)["used"] != float64(0) {
		t.Fatal("quota not released")
	}
}
