package main

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type reviewSourceAction struct {
	Review, Source, Action, Category string
}

type reviewSourceView struct {
	ID, Name, Provider, Group, Language, Reason, Logo, Canonical string
	Programmes                                                   []string
	Backup, CanAssign                                            bool
}

func manualCategory(s *State, key string) bool {
	return s.Categories[key] != nil && key != "adult" && key != "events" && !strings.HasPrefix(key, "event-slots:")
}

func canMoveChannel(c *Channel) bool {
	return c.Event == nil && c.UntimedMatchup == "" && c.IdleSlot == nil && !(len(c.Categories) == 1 && c.Categories[0] == "adult")
}

func canAssignSource(src Source, s *State) bool {
	key := taxonomy(src, s.Settings)[0].key
	return key != "adult" && key != "events" && !emptyEvent.MatchString(src.Name) && !eventSlotSource(src, serviceForSlot(src))
}

func findReview(s *State, id string) *Review {
	for i := range s.Reviews {
		if s.Reviews[i].ID == id {
			return &s.Reviews[i]
		}
	}
	return nil
}

func applyLiveReviewSource(s *State, f reviewSourceAction) error {
	review := findReview(s, f.Review)
	if review == nil {
		return errReviewNotFound
	}
	p := s.Providers[review.Provider]
	if p == nil || !p.Enabled {
		return errReviewNotFound
	}
	_, decisions := liveSourceDecisions(s, p, prepareLineupRules(s.LineupRules))
	if decisions[f.Source].review != f.Review {
		return errReviewNotFound
	}
	i := slices.IndexFunc(p.Streams, func(src Source) bool { return src.ID == f.Source })
	if i < 0 {
		return errReviewNotFound
	}
	src := p.Streams[i]
	switch f.Action {
	case "keep", "drop":
		delete(s.SourceCategories, src.ID)
	case "category":
		if !manualCategory(s, f.Category) || !canAssignSource(src, s) {
			return errors.New("choose a regular category for a regular channel")
		}
		s.SourceCategories[src.ID], f.Action = f.Category, "keep"
	default:
		return errors.New("unknown source action")
	}
	key := "source:" + src.ID
	s.Rules[key], s.RuleLabels[key] = f.Action, p.Name+" · "+src.Name
	return nil
}

func (a *App) readReviewSources(w http.ResponseWriter, r *http.Request, s *State) {
	params := r.URL.Query()
	id, search := params.Get("id"), strings.ToLower(strings.TrimSpace(params.Get("q")))
	rows := make([]reviewSourceView, 0)
	cataloged, backups := 0, 0
	if strings.HasPrefix(id, vodReviewPrefix) {
		rows = a.vodReviewSources(s, id, search)
	} else if review := findReview(s, id); review != nil {
		if p := s.Providers[review.Provider]; p != nil && p.Enabled {
			_, decisions := liveSourceDecisions(s, p, prepareLineupRules(s.LineupRules))
			for _, src := range p.Streams {
				if decisions[src.ID].review != id {
					continue
				}
				row := reviewSourceView{ID: src.ID, Name: src.Name, Provider: p.Name, Group: src.Group, Reason: review.Reason, CanAssign: canAssignSource(src, s)}
				if c := findChannel(s, s.Identities["source:"+src.ID]); c != nil {
					for i, candidate := range c.Sources {
						if candidate.ID == src.ID {
							row.Canonical, row.Backup = c.Name, i > 0
							cataloged++
							if row.Backup {
								backups++
							}
							break
						}
					}
				}
				if !strings.Contains(strings.ToLower(src.Name+" "+src.Group+" "+p.Name+" "+row.Canonical), search) {
					continue
				}
				key := strings.ToLower(strings.TrimSpace(src.TVG))
				guide := p.Guide[key]
				vote := sourceLanguage(src, guide, s.Settings.IncludeSpanish)
				row.Language = map[string]string{"keep": "English signal", "drop": "Non-English signal", "review": "Mixed evidence"}[vote.Decision]
				if row.Language == "" {
					row.Language = "No reliable signal"
				}
				for _, programme := range guide {
					if programme.Title != "" {
						row.Programmes = append(row.Programmes, programme.Title)
						if len(row.Programmes) == 3 {
							break
						}
					}
				}
				if src.Logo != "" || p.GuideLogos[key] != "" {
					row.Logo = "/api/catalog/logo?" + (url.Values{"provider": {p.ID}, "source": {src.ID}}).Encode()
				}
				rows = append(rows, row)
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name != rows[j].Name {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].ID < rows[j].ID
	})
	start, end := page(r, len(rows))
	textJSON(w, http.StatusOK, map[string]any{"total": len(rows), "items": rows[start:end], "cataloged": cataloged, "backups": backups})
}

func (a *App) adminCatalogLogo(w http.ResponseWriter, r *http.Request, s *State) {
	q := r.URL.Query()
	if review := q.Get("review"); review != "" {
		if poster := a.vodReviewPoster(s, review, q.Get("source")); poster != "" {
			a.serveChannelArtwork(w, r, []string{poster})
			return
		}
	} else if id := q.Get("channel"); id != "" {
		number, _ := strconv.Atoi(id)
		if c := findChannel(s, number); c != nil {
			a.serveChannelArtwork(w, r, channelLogoURLs(s, c))
			return
		}
	} else if p := s.Providers[q.Get("provider")]; p != nil && p.Enabled {
		for _, src := range p.Streams {
			if src.ID == q.Get("source") {
				a.serveChannelArtwork(w, r, channelLogoURLs(s, &Channel{Sources: []Source{src}}))
				return
			}
		}
	}
	http.NotFound(w, r)
}
