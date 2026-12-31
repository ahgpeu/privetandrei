// SPDX-License-Identifier: MIT

package bridge

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func decodeEdit(t *testing.T, out string) (map[string]any, string) {
	t.Helper()
	var r struct{ Backup, Summary string }
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(r.Backup), &doc); err != nil {
		t.Fatal(err)
	}
	return doc, r.Summary
}

func link(typ string, settings map[string]any, urlSafe bool) string {
	raw, _ := json.Marshal(map[string]any{"version": 1, "type": typ, "settings": settings})
	if urlSafe {
		return "privetandrei://import?data=" + base64.RawURLEncoding.EncodeToString(raw)
	}
	return "privetandrei://import?data=" + base64.StdEncoding.EncodeToString(raw)
}

func TestApplyLink(t *testing.T) {
	// connection: a new server, named uniquely, control characters gone; works with no backup at all
	conn := link("connection", map[string]any{"serverName": "main", "peerAddress": "5.6.7.8:9\n=x", "privateKey": key, "peerPublicKey": key, "useSrtp": true, "vkLink": "https://vk.com/call/join/AbCdEfGhIjKlMnOp", "vkAuth": true}, true)
	out, err := ApplyLink(backup(""), conn)
	if err != nil {
		t.Fatal(err)
	}
	doc, sum := decodeEdit(t, out)
	s := doc["settings"].(map[string]any)
	srv := s["servers"].([]any)[2].(map[string]any)
	if srv["serverName"] != "main 2" || srv["peerAddress"] != "5.6.7.8:9=x" || srv["vkLink"] != nil || s["vkAuth"] != nil || s["vkLink"] != " https://vk.com/call/join/x \n\n" || !strings.Contains(sum, `"main 2" (SRTP)`) {
		t.Fatalf("connection: %v / %s", srv, sum)
	}
	out, err = ApplyLink("", conn)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := parseBackup(func() string { var r struct{ Backup string }; _ = json.Unmarshal([]byte(out), &r); return r.Backup }())
	if list := b.servers(); len(list) != 1 || list[0].ServerName != "main" {
		t.Fatalf("fresh backup: %+v", list)
	}

	if old, err := ApplyLink("", strings.Replace(conn, "privetandrei:", "vkturnproxy:", 1)); err != nil || old != out { // links given out before the rename
		t.Fatalf("old scheme: %v", err)
	}

	for _, bad := range []string{
		link("calls", map[string]any{"vkLink": "https://vk.com/call/join/AbCdEfGhIjKlMnOp"}, true), // the app makes its own calls
		link("connection", map[string]any{"vkLink": "x"}, true),                                    // connection without a server
		link("full", map[string]any{}, true),                                                       // unknown type
		"wdtt://1.2.3.4:1:2:3:pw:hash",                                                             // another mode's scheme
		"privetandrei://import?data=%%%",                                                           // broken
		"privetandrei://other?data=" + strings.TrimPrefix(conn, "privetandrei://import?data="),
	} {
		if _, err := ApplyLink(backup(""), bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// Links people already have must go on working: these were made by the released
// servers' own code (with made-up keys) and are never to be regenerated.
func TestLinksGivenOut(t *testing.T) {
	for name, given := range map[string]string{
		"server 0.3":                   "privetandrei://import?data=eyJzZXR0aW5ncyI6eyJkbnNTZXJ2ZXJzIjoiMS4xLjEuMSIsIm51bUNvbm5lY3Rpb25zIjozMCwib2JmUHJvZmlsZSI6InJ0cG9wdXMiLCJwZWVyQWRkcmVzcyI6IjIwMy4wLjExMy41OjU2MDAwIiwicGVlclB1YmxpY0tleSI6IlltSmlZbUppWW1KaVltSmlZbUppWW1KaVltSmlZbUppWW1KaVltSmlZbUk9IiwicHJlc2hhcmVkS2V5IjoiWTJOalkyTmpZMk5qWTJOalkyTmpZMk5qWTJOalkyTmpZMk5qWTJOalkyTT0iLCJwcml2YXRlS2V5IjoiWVdGaFlXRmhZV0ZoWVdGaFlXRmhZV0ZoWVdGaFlXRmhZV0ZoWVdGaFlXRT0iLCJzZXJ2ZXJOYW1lIjoiXHUwNDIyXHUwNDM1XHUwNDQxXHUwNDQyIiwidHVubmVsQWRkcmVzcyI6IjEwLjY2LjY2LjcvMjQiLCJ1c2VEVExTIjp0cnVlLCJ1c2VTcnRwIjp0cnVlLCJ1c2VVRFAiOmZhbHNlLCJ1c2VXcmFwIjpmYWxzZSwidXNlV3JhcEEiOmZhbHNlLCJ1c2VXcmFwUyI6ZmFsc2UsInZrQXV0aCI6dHJ1ZSwidmtMaW5rIjoiIn0sInR5cGUiOiJjb25uZWN0aW9uIiwidmVyc2lvbiI6MX0",
		"server 0.7.4's QR code":       "privetandrei://import?data=eyJzZXR0aW5ncyI6eyJkbnNTZXJ2ZXJzIjoiMS4xLjEuMSIsIm51bUNvbm5lY3Rpb25zIjozMCwicGVlckFkZHJlc3MiOiIyMDMuMC4xMTMuNTo1NjAwMCIsInBlZXJQdWJsaWNLZXkiOiJZbUppWW1KaVltSmlZbUppWW1KaVltSmlZbUppWW1KaVltSmlZbUppWW1JPSIsInByZXNoYXJlZEtleSI6IlkyTmpZMk5qWTJOalkyTmpZMk5qWTJOalkyTmpZMk5qWTJOalkyTmpZMk09IiwicHJpdmF0ZUtleSI6IllXRmhZV0ZoWVdGaFlXRmhZV0ZoWVdGaFlXRmhZV0ZoWVdGaFlXRmhZV0U9Iiwic2VydmVyTmFtZSI6ItCi0LXRgdGCIiwidHVubmVsQWRkcmVzcyI6IjEwLjY2LjY2LjcvMjQiLCJ1c2VEVExTIjp0cnVlLCJ1c2VTcnRwIjp0cnVlLCJ2a0F1dGgiOnRydWUsInZrTGluayI6IiJ9LCJ0eXBlIjoiY29ubmVjdGlvbiIsInZlcnNpb24iOjF9",
		"the scheme before the rename": "vkturnproxy://import?data=eyJzZXR0aW5ncyI6eyJkbnNTZXJ2ZXJzIjoiMS4xLjEuMSIsIm51bUNvbm5lY3Rpb25zIjozMCwib2JmUHJvZmlsZSI6InJ0cG9wdXMiLCJwZWVyQWRkcmVzcyI6IjIwMy4wLjExMy41OjU2MDAwIiwicGVlclB1YmxpY0tleSI6IlltSmlZbUppWW1KaVltSmlZbUppWW1KaVltSmlZbUppWW1KaVltSmlZbUk9IiwicHJlc2hhcmVkS2V5IjoiWTJOalkyTmpZMk5qWTJOalkyTmpZMk5qWTJOalkyTmpZMk5qWTJOalkyTT0iLCJwcml2YXRlS2V5IjoiWVdGaFlXRmhZV0ZoWVdGaFlXRmhZV0ZoWVdGaFlXRmhZV0ZoWVdGaFlXRT0iLCJzZXJ2ZXJOYW1lIjoiXHUwNDIyXHUwNDM1XHUwNDQxXHUwNDQyIiwidHVubmVsQWRkcmVzcyI6IjEwLjY2LjY2LjcvMjQiLCJ1c2VEVExTIjp0cnVlLCJ1c2VTcnRwIjp0cnVlLCJ1c2VVRFAiOmZhbHNlLCJ1c2VXcmFwIjpmYWxzZSwidXNlV3JhcEEiOmZhbHNlLCJ1c2VXcmFwUyI6ZmFsc2UsInZrQXV0aCI6dHJ1ZSwidmtMaW5rIjoiIn0sInR5cGUiOiJjb25uZWN0aW9uIiwidmVyc2lvbiI6MX0",
		"server 0.8 with a DION room":  "privetandrei://import?data=eyJzZXR0aW5ncyI6eyJkaW9uTGluayI6Imh0dHBzOi8vZGlvbi52Yy9ldmVudC9yb29tMSIsImRuc1NlcnZlcnMiOiIxLjEuMS4xIiwibnVtQ29ubmVjdGlvbnMiOjMwLCJvYmZQcm9maWxlIjoicnRwb3B1cyIsInBlZXJBZGRyZXNzIjoiMjAzLjAuMTEzLjU6NTYwMDAiLCJwZWVyUHVibGljS2V5IjoiWW1KaVltSmlZbUppWW1KaVltSmlZbUppWW1KaVltSmlZbUppWW1KaVltST0iLCJwcmVzaGFyZWRLZXkiOiJZMk5qWTJOalkyTmpZMk5qWTJOalkyTmpZMk5qWTJOalkyTmpZMk5qWTJNPSIsInByaXZhdGVLZXkiOiJZV0ZoWVdGaFlXRmhZV0ZoWVdGaFlXRmhZV0ZoWVdGaFlXRmhZV0ZoWVdFPSIsInNlcnZlck5hbWUiOiJcdTA0MjJcdTA0MzVcdTA0NDFcdTA0NDIiLCJ0dW5uZWxBZGRyZXNzIjoiMTAuNjYuNjYuNy8yNCIsInVzZURUTFMiOnRydWUsInVzZVNydHAiOnRydWUsInVzZVVEUCI6ZmFsc2UsInVzZVdyYXAiOmZhbHNlLCJ1c2VXcmFwQSI6ZmFsc2UsInVzZVdyYXBTIjpmYWxzZSwidmtBdXRoIjp0cnVlLCJ2a0xpbmsiOiIifSwidHlwZSI6ImNvbm5lY3Rpb24iLCJ2ZXJzaW9uIjoxfQ",
		"WRAP-A":                       "vkturnproxy://import?data=eyJ2ZXJzaW9uIjogMSwgInR5cGUiOiAiY29ubmVjdGlvbiIsICJzZXR0aW5ncyI6IHsidmtMaW5rIjogIiIsICJwZWVyQWRkcmVzcyI6ICIyMDMuMC4xMTMuNTo1NjAwMCIsICJ1c2VXcmFwQSI6IHRydWUsICJ3cmFwQVBhc3N3b3JkIjogInB3IiwgInNlcnZlck5hbWUiOiAiXHUwNDIyXHUwNDM1XHUwNDQxXHUwNDQyIn19",
	} {
		out, err := ApplyLink("", given)
		b := strings.Replace(backupOf(t, out, err), `"settings":{`, `"settings":{"vkLink":"https://calls.myteam.mail.ru/join/x",`, 1)
		st, err := start(t, b)
		if err != nil || st.PeerAddress != "203.0.113.5:56000" || (st.DIONLink != "") != strings.Contains(name, "DION") {
			t.Errorf("%s: %+v %v", name, st, err)
		}
	}
}
