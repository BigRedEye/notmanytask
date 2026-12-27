package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/bigredeye/notmanytask/api"
	"github.com/bigredeye/notmanytask/internal/config"
	"github.com/bigredeye/notmanytask/internal/deadlines"
	"github.com/bigredeye/notmanytask/internal/gitlab"
	"github.com/bigredeye/notmanytask/internal/models"
	"github.com/bigredeye/notmanytask/internal/scorer"
	"github.com/bigredeye/notmanytask/internal/testdb"
)

const gradeConfig = `
scoring:
  maxMark: 10
  defaultGroup: homework
  policies: [{name: hard, kind: linear, spec: {after: 1h, multiplier: 0}}]
  groups:
  - {name: homework, weight: 4, policy: hard}
  - {name: exam, weight: 6}
assignments:
- {title: Practice, tasks: [{task: exercise, score: 100}]}
- title: Colloquiums
  group: exam
  tasks:
  - {task: exam_first, score: 10, kind: manual}
  - {task: exam_second, score: 10, kind: manual, default: auto}
`

func gradeServer(t *testing.T) (*server, *gin.Engine) {
	t.Helper()
	db := testdb.Open(t)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, gradeConfig)
	}))
	t.Cleanup(source.Close)
	cfg := &config.Config{}
	cfg.Groups = config.GroupsConfig{{Name: "hse", DeadlinesURL: source.URL, DeadlinesFormat: "v2"}}
	cfg.Testing.Tokens = []string{"grader"}
	cfg.Grading.Tokens = []string{"teacher"}
	cfg.GitLab.BaseURL = "https://gitlab.invalid"
	cfg.GitLab.Group.ID = 1
	cfg.Server.Cookies.AuthenticationKey = strings.Repeat("ab", 32)
	cfg.Server.Cookies.EncryptionKey = strings.Repeat("cd", 32)
	e := &cfg.Endpoints
	e.Home, e.Flag, e.Retakes, e.Standings = "/", "/flag", "/retakes", "/standings"
	e.Login, e.Logout, e.Signup = "/login", "/logout", "/signup"
	e.TelegramLogin, e.TelegramCallback, e.OauthCallback = "/tg", "/tg/callback", "/oauth"
	e.Api.Report, e.Api.Flag, e.Api.Override = "/api/report", "/api/flag", "/api/override"
	e.Api.ChangeGroup, e.Api.Standings, e.Api.ListGroupMembers = "/api/change", "/api/standings", "/api/group/:group/members"

	log := zap.NewNop()
	d, err := deadlines.NewFetcher(cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	git, err := gitlab.NewClient(cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(cfg, log, db, d, nil, nil, scorer.NewScorer(db, d, git, nil), git)
	t.Cleanup(s.cache.Stop)
	r, err := s.router()
	if err != nil {
		t.Fatal(err)
	}
	return s, r
}

func gradeStudent(t *testing.T, s *server, login string, id int) *models.User {
	t.Helper()
	repo := "https://gitlab.invalid/hse/" + login
	u, err := s.db.AddUser(&models.User{
		GitlabUser: models.GitlabUser{GitlabLogin: &login, GitlabID: &id, Repository: &repo},
		FirstName:  login, GroupName: "hse", HasRetake: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func studentCookie(t *testing.T, s *server, user *models.User) *http.Cookie {
	t.Helper()
	r := gin.New()
	if err := setupAuth(s, r); err != nil {
		t.Fatal(err)
	}
	r.GET("/", func(c *gin.Context) {
		login := loginService{webService{s, s.config, s.logger}}
		if err := login.fillSessionForUser(c, user); err != nil {
			t.Fatal(err)
		}
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	return w.Result().Cookies()[0]
}

func TestGradeBatch(t *testing.T) {
	s, r := gradeServer(t)
	gradeStudent(t, s, "alice", 1)
	gradeStudent(t, s, "bob", 2)
	other := gradeStudent(t, s, "eve", 3)
	other.GroupName = "other"
	if err := s.db.SetUserGroupName(other); err != nil {
		t.Fatal(err)
	}

	post := func(token, body string, code int) api.GradesResponse {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, api.GradesPath, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Token", token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var res api.GradesResponse
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || w.Code != code || res.Ok != (code == 200) || (!res.Ok && res.Error == "") {
			t.Fatalf("want %d for %s, got %d: %s (%v)", code, body, w.Code, w.Body, err)
		}
		return res
	}
	checkEmpty := func() {
		t.Helper()
		if rows, err := s.db.ListOverrides(); err != nil || len(rows) != 0 {
			t.Fatalf("unexpected writes: %+v, %v", rows, err)
		}
	}

	const first = `{"login":"alice","task":"exam_first","score":0}`
	const second = `{"login":"bob","task":"exam_second","score":9}`
	const batch = `{"group":"hse","grades":[` + first + `,` + second + `]}`
	post("", batch, 401)
	post("grader", batch, 401)
	post("teacher", strings.Replace(batch, "hse", "other", 1), 400)
	post("teacher", `{"group":"hse","grades":[]}`, 400)
	post("teacher", strings.Replace(batch, "{", `{"dryRun":true,`, 1), 400)
	post("teacher", batch+batch, 400)
	for _, bad := range []string{
		first,
		`{"login":"unknown","task":"exam_first","score":8}`,
		`{"login":"eve","task":"exam_first","score":8}`,
		`{"login":"alice","task":"missing","score":8}`,
		`{"login":"alice","task":"exercise","action":"reset"}`,
		`{"login":"bob","task":"exam_first","score":11}`,
		`{"login":"bob","task":"exam_first","score":-1}`,
		`{"login":"bob","task":"exam_first","score":10.01}`,
		`{"login":"bob","task":"exam_first","score":0.005}`,
		`{"login":"bob","task":"exam_first","score":6.75000000000000001}`,
		`{"login":"bob","task":"exam_first","score":"6.75"}`,
		`{"login":"bob","task":"exam_first"}`,
		`{"login":"bob","task":"exam_second","action":"auto"}`,
		`{"login":"bob","task":"exam_second","score":0,"action":"pending"}`,
	} {
		post("teacher", strings.Replace(batch, second, bad, 1), 400)
	}
	dry := post("teacher", strings.Replace(batch, "{", `{"dry_run":true,`, 1), 200)
	if len(dry.Changes) != 2 || dry.Changes[0].After != "0" || dry.Changes[1].Before != "auto (default)" {
		t.Fatalf("bad preview: %+v", dry)
	}
	checkEmpty()

	// A failure after the first upsert must roll back the entire import.
	if err := s.db.Exec("ALTER TABLE overridden_scores ADD CONSTRAINT fail_second CHECK (gitlab_login <> 'bob')").Error; err != nil {
		t.Fatal(err)
	}
	post("teacher", batch, 500)
	checkEmpty()
}

func TestManualGradeStandings(t *testing.T) {
	s, r := gradeServer(t)
	alice := gradeStudent(t, s, "alice", 1)
	gradeStudent(t, s, "bob", 2)
	cookie := studentCookie(t, s, alice)
	set := func(login, task string, score float64, status string) {
		t.Helper()
		if err := s.db.AddOverride(login, task, score, status); err != nil {
			t.Fatal(err)
		}
	}
	set("alice", "exercise", 70, models.PipelineStatusSuccess)
	set("bob", "exercise", 80, models.PipelineStatusSuccess)
	set("alice", "exam_first", 7, models.PipelineStatusSuccess)
	set("bob", "exam_first", 0, models.PipelineStatusSuccess)

	request := func(method, path, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if strings.HasPrefix(path, "/api/") {
			req.Header.Set("Token", "grader")
		} else if path != "/standings/hse" {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	check := func(want float64, status string, points float64, contribution, raw string) {
		t.Helper()
		s.cache.Clear()
		var result api.StandingsResponse
		body := request("GET", "/api/standings?group=hse", "", 200)
		if err := json.Unmarshal([]byte(body), &result); err != nil || result.Standings == nil || len(result.Standings.Users) != 2 {
			t.Fatalf("standings: %v, %s", err, body)
		}
		// Bob's final mark is 5, with a higher homework score.
		index := 0
		if want < 5 {
			index = 1
		}
		row, bob := result.Standings.Users[index], result.Standings.Users[1-index]
		if row.User.GitlabLogin != "alice" || row.FinalMark != want || bob.FinalMark != 5 || len(row.Groups) != 2 ||
			len(row.Groups[1].Tasks) != 2 || row.Breakdown == nil {
			t.Fatalf("unexpected standings: %+v, %+v", row, bob)
		}
		exams := row.Groups[1].Tasks
		if exams[0].Score != 7 || exams[1].Status != status || exams[1].Score != points {
			t.Fatalf("unexpected manual tasks: %+v", exams)
		}
		for _, path := range []string{"/standings/hse", "/retakes"} {
			page := request("GET", path, "", 200)
			_, rows, _ := strings.Cut(page, "<tbody>")
			a, b := strings.Index(rows, "alice"), strings.Index(rows, "bob")
			if !strings.Contains(page, "exam_first") || !strings.Contains(page, "exam_second") ||
				a < 0 || b < 0 || (a < b) != (index == 0) {
				t.Fatalf("missing exam columns or wrong order in %s", path)
			}
			aliceRow, _, _ := strings.Cut(rows[a:], "</tr>")
			if !strings.Contains(aliceRow, fmt.Sprintf("<td>%g</td>", want)) ||
				(status != scorer.TaskStatusScored && !strings.Contains(aliceRow, status)) {
				t.Fatalf("wrong grade in %s: %s", path, aliceRow)
			}
			bobRow, _, _ := strings.Cut(rows[b:], "</tr>")
			if !strings.Contains(bobRow, "<td>5</td>") || !strings.Contains(bobRow, "4.57") {
				t.Fatalf("missing another student's final or automatic mark in %s: %s", path, bobRow)
			}
		}
		home := request("GET", "/", "", 200)
		breakdown, cards, _ := strings.Cut(home, "</table>")
		_, exam, _ := strings.Cut(breakdown, "exam_second")
		exam, _, _ = strings.Cut(exam, "</tr>")
		if !strings.Contains(breakdown, "homework") || !strings.Contains(exam, "<td>"+contribution+"</td>") ||
			strings.Contains(exam, ">auto<") != (status == scorer.TaskStatusAuto) ||
			!strings.Contains(breakdown, "<th>"+raw+"</th>") {
			t.Fatalf("wrong grade breakdown for %s: %s", status, breakdown)
		}
		_, second, found := strings.Cut(cards, "exam_second")
		if !strings.Contains(home, fmt.Sprintf("Final mark: %g / 10", want)) ||
			!found || strings.Contains(home, "0001") {
			t.Fatalf("incorrect grade or exam date on Tasks: %s", home)
		}
		title, rest, _ := strings.Cut(second, "</h3>")
		score, _, _ := strings.Cut(rest, "</p>")
		if strings.Contains(title, "auto") != (status == scorer.TaskStatusAuto) || strings.Contains(score, "auto") {
			t.Fatalf("unexpected auto label for %s: title %q, score %q", status, title, score)
		}
	}
	check(7, scorer.TaskStatusAuto, 7, "2.100", "7.000")
	set("alice", "exam_second", 0, models.PipelineStatusPending)
	check(0, scorer.TaskStatusPending, 0, "—", "—")
	set("alice", "exam_second", 10, models.PipelineStatusSuccess)
	check(8, scorer.TaskStatusScored, 10, "3.000", "7.900")
	set("alice", "exam_second", 0, models.PipelineStatusSuccess)
	check(5, scorer.TaskStatusScored, 0, "0.000", "4.900")
	if err := s.db.RemoveOverride("alice", "exam_second"); err != nil {
		t.Fatal(err)
	}
	check(7, scorer.TaskStatusAuto, 7, "2.100", "7.000")

	request("POST", "/api/override", "login=alice&task=exam_second&score=3&status=success", 400)
	request("POST", "/api/flag", "token=grader&task=exam_second", 400)
	old, err := s.db.CreateFlag("exam_second")
	if err != nil {
		t.Fatal(err)
	}
	if body := request("POST", "/flag", "flag="+url.QueryEscape(old.ID), 200); !strings.Contains(body, "Unknown flag") {
		t.Fatal("student could submit a flag for a manual task")
	}
	if flags, err := s.db.ListUserFlags("alice"); err != nil || len(flags) != 0 {
		t.Fatalf("unexpected accepted flags: %v, %v", flags, err)
	}
	check(7, scorer.TaskStatusAuto, 7, "2.100", "7.000")

	// Legacy writes to homework still work, and changing homework recomputes the auto.
	body := request("POST", "/api/flag", "token=grader&task=exercise", 200)
	var flag api.FlagResponse
	if err := json.Unmarshal([]byte(body), &flag); err != nil || flag.Flag == "" {
		t.Fatalf("flag creation failed: %s, %v", body, err)
	}
	request("POST", "/flag", "flag="+url.QueryEscape(flag.Flag), 200)
	if flags, err := s.db.ListUserFlags("alice"); err != nil || len(flags) != 1 || flags[0].Task != "exercise" {
		t.Fatalf("expected homework flag: %v, %v", flags, err)
	}
	request("POST", "/api/override", "login=alice&task=exercise&score=40&status=success", 200)
	check(5, scorer.TaskStatusAuto, 37.0/7, "1.586", "5.286")

	// A stale out-of-range record must fail consistently, without caching a partial table.
	set("alice", "exam_second", 11, models.PipelineStatusSuccess)
	s.cache.Clear()
	request("GET", "/standings/hse", "", 500)
	request("GET", "/api/standings?group=hse", "", 500)
	request("GET", "/", "", 500)
}
