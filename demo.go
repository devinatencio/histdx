package main

import (
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
	"github.com/devinatencio/histdx/internal/tui"
)

// runDemo opens the timeline over a synthetic year of history. It never touches
// the real database: this is the "what does it look like once you have data"
// tour, and the source of README screenshots.
func runDemo(noAnim bool) {
	ix := analyze.Build(generateYear())
	m := tui.New(tui.Options{
		Index:  ix,
		Labels: demoLabels(),
		Doctor: []string{
			"this is synthetic data, generated for the demo",
			"run `histdx` to see your own history",
			"run `histdx doctor` to check how much you are keeping",
		},
		NoAnim: noAnim,
		Theme:  themeMode,
		Title:  "histdx demo",
	})
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		fatal("%v", err)
	}
}

// demoLabels give the catalog something curated to show in the demo.
func demoLabels() []tui.Label {
	return []tui.Label{
		{Name: "dev stack", Signature: "docker compose up", Template: "docker compose up -d"},
		{Name: "deploy api", Signature: "kubectl rollout restart", Template: "kubectl rollout restart deploy/api -n prod"},
		{Name: "sync", Signature: "git pull", Template: "git pull --rebase"},
		{Name: "ship", Signature: "make build", Template: "make build && make test"},
		{Name: "ssh host", Signature: "ssh", Template: "ssh {host}"},
	}
}

var demoDirs = []string{
	"~/Code/vespid", "~/Code/vespid", "~/Code/vespid",
	"~/Code/lsdx", "~/Code/portdx", "~/Code/atlas", "~/Code/site",
	"~/Code/vespid/internal/server", "~/Code/vespid/web",
}

func generateYear() []store.Event {
	rng := rand.New(rand.NewSource(42))
	now := time.Now()
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	start := end.AddDate(-1, 0, 0)
	home, _ := os.UserHomeDir()
	dirs := make([]string, len(demoDirs))
	for i, d := range demoDirs {
		dirs[i] = expandHome(d, home)
	}

	sessions := []func(r *rand.Rand) []string{
		morningTriage, featureWork, dockerLoop, deployLoop, testLoop,
		writingDocs, infraLoop, dataLoop,
	}

	var events []store.Event
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		weekday := d.Weekday()
		p := 0.88
		if weekday == time.Saturday || weekday == time.Sunday {
			p = 0.34
		}
		// A couple of holidays.
		if (d.Month() == time.July && (d.Day() == 3 || d.Day() == 4)) ||
			(d.Month() == time.December && d.Day() >= 24 && d.Day() <= 27) {
			continue
		}
		if rng.Float64() > p {
			continue
		}
		nSessions := 2 + rng.Intn(2)
		if weekday == time.Saturday {
			nSessions = 1 + rng.Intn(2)
		}
		if weekday == time.Sunday {
			nSessions = 1
		}
		hour := 8 + rng.Intn(3)
		for s := 0; s < nSessions; s++ {
			pick := sessions[rng.Intn(len(sessions))]
			cmds := pick(rng)
			baseDir := dirs[rng.Intn(len(dirs))]
			ts := time.Date(d.Year(), d.Month(), d.Day(), hour, rng.Intn(60), rng.Intn(60), 0, time.Local)
			for _, c := range cmds {
				ts = ts.Add(time.Duration(20+rng.Intn(400)) * time.Second)
				dir := baseDir
				exit := 0
				if rng.Float64() < 0.06 {
					exit = 1 + rng.Intn(2)
				}
				dur := int64(30 + rng.Intn(4000))
				if exit != 0 {
					dur = int64(80 + rng.Intn(1200))
				}
				events = append(events, store.Event{
					TS:         ts.Unix(),
					Cmd:        c,
					CWD:        dir,
					Exit:       exit,
					DurationMS: dur,
					Host:       "macbook",
					Source:     "demo",
				})
			}
			hour += 2 + rng.Intn(3)
			if hour > 21 {
				hour = 21
			}
		}
	}

	// Guarantee a couple of memorable moments to search for.
	moments := []struct {
		day  int
		cmd  string
		cwd  string
		fail bool
	}{
		{-40, "openssl x509 -in cert.pem -noout -dates", "~/Code/vespid", true},
		{-33, "rsync -avz --delete dist/ prod:/srv/vespid/", "~/Code/vespid", false},
		{-21, "pg_dump -Fc vespid > backups/vespid.dump", "~/Code/vespid", false},
		{-9, "docker build --no-cache -t registry.dev/vespid:1.24 .", "~/Code/vespid", true},
		{-2, "kubectl rollout restart deploy/api -n prod", "~/Code/vespid", false},
	}
	for i, mo := range moments {
		d := end.AddDate(0, 0, mo.day)
		ts := time.Date(d.Year(), d.Month(), d.Day(), 15, 20+i, 7, 0, time.Local)
		exit := 0
		if mo.fail {
			exit = 1
		}
		events = append(events, store.Event{
			TS: ts.Unix(), Cmd: mo.cmd, CWD: expandHome(mo.cwd, home), Exit: exit,
			DurationMS: int64(300 + i*200), Host: "macbook", Source: "demo",
		})
	}

	for i := range events {
		events[i].ID = int64(i + 1)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].TS < events[j].TS })
	return events
}

func expandHome(p, home string) string {
	if strings.HasPrefix(p, "~/") && home != "" {
		return filepath.Join(home, strings.TrimPrefix(p, "~/"))
	}
	return p
}

func morningTriage(r *rand.Rand) []string {
	return []string{
		"git status", "git pull --rebase", "git log --oneline -10",
		"ls", "rg TODO src", "go test ./...", "git diff --stat",
		"docker compose ps", "curl -s localhost:8080/health",
	}
}

func featureWork(r *rand.Rand) []string {
	files := []string{"internal/server/handler.go", "internal/store/query.go", "cmd/api/main.go", "internal/auth/token.go"}
	f := files[r.Intn(len(files))]
	branch := []string{"feat/history-search", "fix/proxy-headers", "chore/deps", "feat/heatmap"}[r.Intn(4)]
	return []string{
		"git switch " + branch,
		"nvim " + f,
		"go test ./... -run TestHandler",
		"git add .",
		`git commit -m "handle empty result sets"`,
		"git push origin HEAD",
		"make lint",
	}
}

func dockerLoop(r *rand.Rand) []string {
	return []string{
		"docker compose build api",
		"docker compose up -d",
		"docker compose logs -f api --tail 50",
		"docker ps",
		"docker compose exec api sh",
		"docker system df",
		"docker compose down",
	}
}

func deployLoop(r *rand.Rand) []string {
	return []string{
		"git status", "make build", "make test", "./scripts/version.sh",
		"kubectl get pods -n prod", "kubectl rollout status deploy/api -n prod",
		"kubectl logs -f deploy/api -n prod --tail 100",
		"kubectl rollout restart deploy/api -n prod",
	}
}

func testLoop(r *rand.Rand) []string {
	return []string{
		"go test ./... -count=1", "go test ./... -race",
		"go vet ./...", "staticcheck ./...",
		"gotestsum --format testname",
	}
}

func writingDocs(r *rand.Rand) []string {
	return []string{
		"rg -n \"TODO|FIXME\" .", "nvim README.md", "git diff",
		"git add README.md", `git commit -m "docs: explain import pipeline"`,
		"mdbook build", "open http://localhost:3000",
	}
}

func infraLoop(r *rand.Rand) []string {
	return []string{
		"ssh prod-1",
		"ssh staging",
		"ssh web01",
		"terraform plan -var-file=prod.tfvars",
		"terraform apply -var-file=prod.tfvars",
		"ssh prod-1 systemctl status vespid",
		"ssh prod-1 journalctl -u vespid -n 100 --no-pager",
		"scp dist/vespid_linux_amd64 prod-1:/usr/local/bin/vespid",
		"ssh prod-1 sudo systemctl restart vespid",
	}
}

func dataLoop(r *rand.Rand) []string {
	return []string{
		"psql -h localhost -U vespid vespid",
		`psql -c "select count(*) from events"`,
		"pg_dump -Fc vespid > backups/vespid.dump",
		"sqlite3 ~/.local/share/atuin/history.db '.tables'",
		"jq '.items | length' response.json",
	}
}
