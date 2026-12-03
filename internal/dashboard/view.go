package dashboard

import (
	"net/http"
	"net/url"
	"strconv"

	"docsync/internal/core"
)

type pager struct {
	First, Last, Total, Current, Pages int
	Previous, Next                     string
}

func pagination(args url.Values, page, size, total int) pager {
	p := pager{Total: total, Pages: max(1, (total+size-1)/size)}
	p.Current = max(1, min(page, p.Pages))
	if total > 0 {
		p.First = (p.Current-1)*size + 1
		p.Last = min(p.First+size-1, total)
	}
	args = cloneQuery(args)
	link := func(page int) string {
		args.Set("page", strconv.Itoa(page))
		return "/?" + args.Encode()
	}
	if p.Current > 1 {
		p.Previous = link(p.Current - 1)
	}
	if p.Current < p.Pages {
		p.Next = link(p.Current + 1)
	}
	return p
}

func cloneQuery(src url.Values) url.Values {
	dst := make(url.Values, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

type dashboardView struct {
	State                           core.Snapshot
	CSRF, Notice                    string
	CanSetUpChrome                  bool
	Collections                     map[string]string
	BridgeNeedsUpdate               bool
	View, Collection, Status        string
	SectionFilter, BackToRuns       string
	Page                            pager
	ActiveSections, StoppedSections []core.SectionStatus
	Documents                       []core.DocumentStatus
	LibraryCounts                   core.Counts
	HistoryCollections              []core.CollectionStatus
	CollectionRows                  []collectionRow
	CollectionName                  string
	DeleteCollection                bool
	PublicPageCollections           []core.CollectionStatus
	Activity                        core.ActivityPage
	RunRequested                    bool
}

type collectionRow struct {
	core.CollectionStatus
	State, Root string
}

func (s *server) dashboard(w http.ResponseWriter, r *http.Request) {
	state, err := s.engine.DashboardSnapshot(r.Context())
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	v := dashboardView{
		State: state, CSRF: s.csrf, Notice: query.Get("notice"),
		CanSetUpChrome: s.setup != nil, Collections: make(map[string]string, len(state.Collections)),
		BridgeNeedsUpdate: s.setup != nil && state.BrowserConnected && len(state.Browsers) == 0 && s.setup.BridgeNeedsUpdate(),
		View:              query.Get("view"), Collection: query.Get("collection"), Status: query.Get("status"),
	}
	for _, collection := range state.Collections {
		v.Collections[collection.ID] = collection.Name
		if !collection.Section {
			v.PublicPageCollections = append(v.PublicPageCollections, collection)
		}
	}
	v.HistoryCollections = append(v.HistoryCollections, state.Collections...)
	for _, collection := range state.InactiveCollections {
		v.Collections[collection.ID] = collection.Name
		v.HistoryCollections = append(v.HistoryCollections, collection)
	}
	args := url.Values{"view": {v.View}}
	if v.Collection != "" {
		args.Set("collection", v.Collection)
	}

	switch v.View {
	case "collections":
		v.DeleteCollection = query.Get("operation") == "delete"
		sections := make(map[string]core.SectionStatus, len(state.Sections))
		for _, section := range state.Sections {
			sections[section.ID] = section
		}
		for _, collection := range v.HistoryCollections {
			row := collectionRow{CollectionStatus: collection, State: "current"}
			if section, exists := sections[collection.ID]; exists {
				row.State, row.Root = section.State, section.Root
				if row.State == "stopped" {
					row.Documents = section.Saved
				}
			} else if !collection.Active {
				row.State = "stopped"
			}
			v.CollectionRows = append(v.CollectionRows, row)
		}
		v.CollectionName = v.Collections[v.Collection]
		if v.Collection == "" {
			v.Page = pagination(url.Values{"view": {"collections"}}, page, 20, len(v.CollectionRows))
			v.CollectionRows = v.CollectionRows[max(0, v.Page.First-1):v.Page.Last]
		}
	case "library":
		const size = 20
		switch v.Status {
		case "saved", "pending", "running", "failed", "outdated":
			args.Set("status", v.Status)
		default:
			v.Status = ""
		}
		for _, document := range state.Documents {
			if v.Collection != "" && v.Collection != document.Collection {
				continue
			}
			if document.Revision > 0 {
				v.LibraryCounts.Indexed++
				if document.Status != "current" {
					v.LibraryCounts.Outdated++
				}
			}
			switch document.Status {
			case "pending":
				v.LibraryCounts.Pending++
			case "running":
				v.LibraryCounts.Running++
			case "failed":
				v.LibraryCounts.Failed++
			}
			switch v.Status {
			case "saved":
				if document.Revision == 0 {
					continue
				}
			case "outdated":
				if document.Revision == 0 || document.Status == "current" {
					continue
				}
			default:
				if v.Status != "" && v.Status != document.Status {
					continue
				}
			}
			v.Documents = append(v.Documents, document)
		}
		v.Page = pagination(args, page, size, len(v.Documents))
		v.Documents = v.Documents[max(0, v.Page.First-1):v.Page.Last]
	case "activity":
		const size = 20
		run := query.Get("run")
		v.RunRequested = run != ""
		back := cloneQuery(args)
		from, _ := strconv.Atoi(query.Get("from"))
		if from > 1 {
			back.Set("page", strconv.Itoa(from))
		}
		v.BackToRuns = "/?" + back.Encode()
		if v.RunRequested {
			args.Set("run", run)
			if from > 1 {
				args.Set("from", strconv.Itoa(from))
			}
		}
		v.Activity, err = s.engine.Activity(r.Context(), v.Collection, run, page, size)
		if err != nil {
			http.Error(w, "Activity unavailable", http.StatusServiceUnavailable)
			return
		}
		v.Page = pagination(args, v.Activity.Page, size, v.Activity.RunCount+v.Activity.JobCount)
	case "controls":
	default:
		v.View = "sources"
		args = url.Values{"view": {"sources"}}
		const size = 8
		for _, section := range state.Sections {
			if section.State == "stopped" {
				v.StoppedSections = append(v.StoppedSections, section)
			} else {
				v.ActiveSections = append(v.ActiveSections, section)
			}
		}
		if query.Get("sections") == "stopped" {
			v.SectionFilter = "stopped"
			args.Set("sections", "stopped")
			v.Page = pagination(args, page, size, len(v.StoppedSections))
			v.StoppedSections = v.StoppedSections[max(0, v.Page.First-1):v.Page.Last]
		} else {
			v.Page = pagination(args, page, size, len(v.ActiveSections))
			v.ActiveSections = v.ActiveSections[max(0, v.Page.First-1):v.Page.Last]
			if len(v.StoppedSections) > size {
				v.StoppedSections = v.StoppedSections[:size]
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.templates.ExecuteTemplate(w, "dashboard.html", v)
}
