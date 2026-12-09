package testprovider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const Username = "fixture-user"
const Password = "fixture-pass"

func Handler(variant string, now time.Time) http.Handler {
	second := variant == "alternate"
	names := []string{"Northstar FHD", "Hearth Holiday HD", "Unknown station", "Foreign station", "Metro 8 News"}
	groups := []string{"UK | Entertainment", "UK | Winter Christmas", "Unclassified", "Bulgaria", "US | News"}
	if second {
		names = []string{"Northern Originals", "Hearth Holiday", "Mystery station", "Foreign station", "Metro 8 News FHD"}
		groups = []string{"UK TV", "UK | Winter Christmas", "Unclassified", "French TV", "USA | Local news"}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("username") != Username || q.Get("password") != Password {
			http.Error(w, "fixture unauthorized", 401)
			return
		}
		w.Header().Set("ETag", `"fictional-provider-v1"`)
		w.Header().Set("Last-Modified", now.Add(-time.Hour).UTC().Format(http.TimeFormat))
		if r.Header.Get("If-None-Match") == `"fictional-provider-v1"` {
			w.WriteHeader(304)
			return
		}
		switch r.URL.Path {
		case "/player_api.php":
			w.Header().Set("Content-Type", "application/json")
			out := json.NewEncoder(w)
			switch q.Get("action") {
			case "get_live_categories":
				categories := []map[string]any{}
				for i, g := range groups {
					categories = append(categories, map[string]any{"category_id": fmt.Sprint(i + 1), "category_name": g})
				}
				_ = out.Encode(categories)
			case "get_live_streams":
				rows := []map[string]any{}
				for i, n := range names {
					id := ""
					if i == 0 || i == 4 {
						id = fmt.Sprintf("%s-%d", variant, i)
					}
					rows = append(rows, map[string]any{"stream_id": 101 + i, "name": n, "category_id": i + 1, "epg_channel_id": id})
				}
				_ = out.Encode(rows)
			default:
				_ = out.Encode(map[string]any{"user_info": map[string]any{"auth": 1, "status": "Active", "exp_date": fmt.Sprint(now.Add(720 * time.Hour).Unix()), "active_cons": "0", "max_connections": "2"}})
			}
		case "/xmltv.php":
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><tv>`)
			for _, i := range []int{0, 4} {
				id := fmt.Sprintf("%s-%d", variant, i)
				fmt.Fprintf(w, `<channel id="%s"><display-name>Fixture</display-name></channel>`, id)
				for j, title := range []string{"Sunrise Stories", "World in Focus", "Studio Today", "Afternoon Dispatch", "Evening Report"} {
					if i == 4 {
						title = "Metro " + title
					}
					start := now.UTC().Truncate(time.Hour).Add(time.Duration(j) * time.Hour)
					fmt.Fprintf(w, `<programme channel="%s" start="%s" stop="%s"><title lang="en">%s</title></programme>`, id, start.Format("20060102150405 -0700"), start.Add(time.Hour).Format("20060102150405 -0700"), title)
				}
			}
			fmt.Fprint(w, "</tv>")
		default:
			http.Error(w, "fixture does not serve media", 404)
		}
	})
}
