// Package bench generates large, realistic event sets for benchmarking.
package bench

import (
	"fmt"
	"math/rand"
	"time"

	"github.com/devinatencio/histdx/internal/store"
)

var repos = []string{
	"/Users/bench/Code/vespid",
	"/Users/bench/Code/vespid",
	"/Users/bench/Code/lsdx",
	"/Users/bench/Code/portdx",
	"/Users/bench/Code/atlas",
	"/Users/bench/Code/site",
	"/Users/bench/Code/agent",
	"/Users/bench/Code/infra",
	"/srv/app",
}

var subdirs = []string{"", "", "", "/internal", "/internal/server", "/web", "/cmd", "/scripts"}

type kind int

const (
	kGit kind = iota
	kGo
	kDocker
	kK8s
	kOps
	kData
	kDocs
)

// Generate returns n events in time order, spread over up to seven years.
// Weekdays are heavy, weekends light, sessions are coherent per project.
func Generate(n int) []store.Event {
	rng := rand.New(rand.NewSource(42))
	end := time.Now().Add(-time.Hour)
	start := end.AddDate(-7, 0, 0)
	start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.Local)

	out := make([]store.Event, 0, n)
	id := int64(0)
	k := 0

	for day := 0; len(out) < n; day++ {
		d := start.AddDate(0, 0, day)
		if d.After(end) {
			break
		}
		weekend := d.Weekday() == time.Saturday || d.Weekday() == time.Sunday
		target := 430 + rng.Intn(90)
		if weekend {
			if rng.Float64() < 0.35 {
				continue
			}
			target = 90 + rng.Intn(80)
		}
		sessions := 3 + rng.Intn(3)
		if weekend {
			sessions = 1 + rng.Intn(2)
		}
		ts := time.Date(d.Year(), d.Month(), d.Day(), 8+rng.Intn(2), rng.Intn(60), 0, 0, time.Local)
		dayEnd := d.AddDate(0, 0, 1)
		for s := 0; s < sessions && len(out) < n; s++ {
			// A real pause between sessions; not an overlapping start time.
			ts = ts.Add(time.Duration(25+rng.Intn(95)) * time.Minute)
			if !ts.Before(dayEnd) {
				break
			}
			dir := repos[rng.Intn(len(repos))]
			if rng.Float64() < 0.5 {
				dir += subdirs[rng.Intn(len(subdirs))]
			}
			kd := kind(rng.Intn(7))
			count := target / sessions
			count += rng.Intn(11) - 5
			if count < 5 {
				count = 5
			}
			for c := 0; c < count && len(out) < n; c++ {
				ts = ts.Add(time.Duration(15+rng.Intn(260)) * time.Second)
				if !ts.Before(dayEnd) {
					break
				}
				cmd := command(rng, kd, k)
				k++
				exit := 0
				if rng.Float64() < 0.05 {
					exit = 1 + rng.Intn(2)
				}
				dur := int64(20 + rng.Intn(2500))
				if exit != 0 {
					dur = int64(40 + rng.Intn(900))
				}
				switch kd {
				case kGo:
					dur = int64(300 + rng.Intn(9000))
				case kDocker:
					dur = int64(100 + rng.Intn(3000))
				}
				id++
				out = append(out, store.Event{
					ID:         id,
					TS:         ts.Unix(),
					Cmd:        cmd,
					CWD:        dir,
					Exit:       exit,
					DurationMS: dur,
					Host:       "bench",
					Source:     "bench",
				})
			}
		}
	}
	return out
}

func command(rng *rand.Rand, kd kind, k int) string {
	switch kd {
	case kGit:
		switch rng.Intn(10) {
		case 0:
			return "git status"
		case 1:
			return "git add ."
		case 2:
			return fmt.Sprintf(`git commit -m "update handler %d"`, k%97)
		case 3:
			return "git push"
		case 4:
			return "git pull --rebase"
		case 5:
			return "git diff"
		case 6:
			return "git log --oneline -20"
		case 7:
			return fmt.Sprintf("git switch feat/branch-%d", k%23)
		case 8:
			return "git stash"
		default:
			return "git fetch --all"
		}
	case kGo:
		switch rng.Intn(10) {
		case 0:
			return "go test ./..."
		case 1:
			return "go build ./..."
		case 2:
			return "go vet ./..."
		case 3:
			return "go test ./... -race"
		case 4:
			return fmt.Sprintf("go test ./internal/pkg%d -run TestHandler", k%31)
		case 5:
			return "go mod tidy"
		case 6:
			return "go run ."
		case 7:
			return fmt.Sprintf("nvim internal/pkg%d/handler.go", k%31)
		case 8:
			return fmt.Sprintf("nvim cmd/api/main.go")
		default:
			return "staticcheck ./..."
		}
	case kDocker:
		switch rng.Intn(10) {
		case 0:
			return "docker compose up -d"
		case 1:
			return "docker compose logs -f api --tail 100"
		case 2:
			return fmt.Sprintf("docker build -t app:%d .", k%40)
		case 3:
			return "docker ps"
		case 4:
			return "docker exec -it api sh"
		case 5:
			return "docker compose down"
		case 6:
			return "docker compose build api"
		case 7:
			return fmt.Sprintf("docker pull registry.dev/app:%d", k%40)
		case 8:
			return "docker system df"
		default:
			return "docker images"
		}
	case kK8s:
		switch rng.Intn(10) {
		case 0:
			return "kubectl get pods -n prod"
		case 1:
			return "kubectl logs -f deploy/api -n prod --tail 100"
		case 2:
			return "kubectl rollout restart deploy/api -n prod"
		case 3:
			return "kubectl rollout status deploy/api -n prod"
		case 4:
			return fmt.Sprintf("kubectl get pods -n ns%d", k%7)
		case 5:
			return "kubectl describe pod api-0 -n prod"
		case 6:
			return "kubectl top pods -n prod"
		case 7:
			return "helm list -A"
		case 8:
			return "kubectl config current-context"
		default:
			return "kubectl apply -f k8s/api.yaml"
		}
	case kOps:
		switch rng.Intn(10) {
		case 0:
			return fmt.Sprintf("ssh prod-%d", 1+k%4)
		case 1:
			return fmt.Sprintf("ssh prod-%d systemctl status app", 1+k%4)
		case 2:
			return "scp dist/app_linux_amd64 prod-1:/usr/local/bin/app"
		case 3:
			return "terraform plan -var-file=prod.tfvars"
		case 4:
			return "terraform apply -var-file=prod.tfvars"
		case 5:
			return "aws s3 ls s3://app-backups/"
		case 6:
			return "rsync -avz --delete dist/ prod-1:/srv/app/"
		case 7:
			return fmt.Sprintf("ping -c 3 host%d.internal", k%9)
		case 8:
			return "uptime"
		default:
			return "df -h"
		}
	case kData:
		switch rng.Intn(10) {
		case 0:
			return "psql -h localhost -U app app"
		case 1:
			return `psql -c "select count(*) from events"`
		case 2:
			return "pg_dump -Fc app > backups/app.dump"
		case 3:
			return `sqlite3 ~/.local/share/atuin/history.db '.tables'`
		case 4:
			return "jq '.items | length' response.json"
		case 5:
			return fmt.Sprintf(`curl -s "localhost:8080/api/v1/items?page=%d"`, k%20)
		case 6:
			return "redis-cli info"
		case 7:
			return "mongo --eval 'db.stats()'"
		case 8:
			return "du -sh *"
		default:
			return "tar -czf backup-%d.tar.gz data"
		}
	default: // docs / misc
		switch rng.Intn(10) {
		case 0:
			return "rg TODO src"
		case 1:
			return "ls -la"
		case 2:
			return "cd .."
		case 3:
			return "cat README.md"
		case 4:
			return "tail -f logs/app.log"
		case 5:
			return "make build"
		case 6:
			return "make test"
		case 7:
			return fmt.Sprintf("echo iteration-%d", k)
		case 8:
			return "pwd"
		default:
			return "clear"
		}
	}
}
