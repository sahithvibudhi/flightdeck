package db

import (
	"database/sql"

	"github.com/google/uuid"
)

type Config struct {
	AdminUsername       string
	AdminPassword       string
	JWTSecret           string
	PanelDomain         sql.NullString
	GitToken            sql.NullString
	NotifyDiscord       string
	NotifyTelegramToken string
	NotifyTelegramChat  string
	NotifyWebhook       string
}

func GetConfig(db *sql.DB) (*Config, error) {
	var c Config
	err := db.QueryRow(
		`SELECT admin_username, admin_password, jwt_secret, panel_domain, git_token,
			notify_discord, notify_telegram_token, notify_telegram_chat, notify_webhook
		FROM config WHERE id = 1`,
	).Scan(&c.AdminUsername, &c.AdminPassword, &c.JWTSecret, &c.PanelDomain, &c.GitToken,
		&c.NotifyDiscord, &c.NotifyTelegramToken, &c.NotifyTelegramChat, &c.NotifyWebhook)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func UpdateNotifications(db *sql.DB, discord, telegramToken, telegramChat, webhook string) error {
	_, err := db.Exec(
		`UPDATE config SET notify_discord = ?, notify_telegram_token = ?, notify_telegram_chat = ?, notify_webhook = ? WHERE id = 1`,
		discord, telegramToken, telegramChat, webhook,
	)
	return err
}

func InsertConfig(db *sql.DB, c *Config) error {
	_, err := db.Exec(
		`INSERT INTO config (admin_username, admin_password, jwt_secret, panel_domain, git_token) VALUES (?, ?, ?, ?, ?)`,
		c.AdminUsername, c.AdminPassword, c.JWTSecret, c.PanelDomain, c.GitToken,
	)
	return err
}

func UpdatePanelDomain(db *sql.DB, domain sql.NullString) error {
	_, err := db.Exec(`UPDATE config SET panel_domain = ? WHERE id = 1`, domain)
	return err
}

func UpdatePassword(db *sql.DB, hash string) error {
	_, err := db.Exec(`UPDATE config SET admin_password = ? WHERE id = 1`, hash)
	return err
}

func UpdateGitToken(db *sql.DB, token sql.NullString) error {
	_, err := db.Exec(`UPDATE config SET git_token = ? WHERE id = 1`, token)
	return err
}

type App struct {
	ID            string
	Name          string
	RepoURL       sql.NullString
	Branch        sql.NullString
	Port          int
	StartCmd      string
	BuildCmd      string
	WorkDir       string
	WebhookSecret string
	HealthPath    string
	ActivePort    int
	Status        string
	PID           sql.NullInt64
	LogPath       string
	CreatedAt     string
	// RunningDeployment is the deployment whose code the process runs. Empty
	// for apps last started before this was recorded.
	RunningDeployment string
}

/*
EffectivePort is the port the app is currently reachable on. During
zero-downtime deploys the process alternates between the configured
port and its standby, tracked in active_port.
*/
func (a *App) EffectivePort() int {
	if a.ActivePort > 0 {
		return a.ActivePort
	}
	return a.Port
}

func ListApps(db *sql.DB) ([]App, error) {
	rows, err := db.Query(
		`SELECT id, name, repo_url, branch, port, start_cmd, build_cmd, work_dir, webhook_secret, health_path, active_port, status, pid, log_path, created_at, running_deployment FROM apps ORDER BY created_at`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var apps []App
	for rows.Next() {
		var a App
		if err := rows.Scan(&a.ID, &a.Name, &a.RepoURL, &a.Branch, &a.Port, &a.StartCmd, &a.BuildCmd, &a.WorkDir, &a.WebhookSecret, &a.HealthPath, &a.ActivePort, &a.Status, &a.PID, &a.LogPath, &a.CreatedAt, &a.RunningDeployment); err != nil {
			return nil, err
		}
		apps = append(apps, a)
	}
	return apps, rows.Err()
}

func GetApp(db *sql.DB, id string) (*App, error) {
	var a App
	err := db.QueryRow(
		`SELECT id, name, repo_url, branch, port, start_cmd, build_cmd, work_dir, webhook_secret, health_path, active_port, status, pid, log_path, created_at, running_deployment FROM apps WHERE id = ?`, id,
	).Scan(&a.ID, &a.Name, &a.RepoURL, &a.Branch, &a.Port, &a.StartCmd, &a.BuildCmd, &a.WorkDir, &a.WebhookSecret, &a.HealthPath, &a.ActivePort, &a.Status, &a.PID, &a.LogPath, &a.CreatedAt, &a.RunningDeployment)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func AppNameTaken(db *sql.DB, name string) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM apps WHERE name = ?`, name).Scan(&n)
	return n > 0, err
}

func NextPort(db *sql.DB) (int, error) {
	var port sql.NullInt64
	err := db.QueryRow(`SELECT port FROM apps ORDER BY port DESC LIMIT 1`).Scan(&port)
	if err == sql.ErrNoRows || !port.Valid {
		return 4000, nil
	}
	if err != nil {
		return 0, err
	}
	return int(port.Int64) + 1, nil
}

func InsertApp(db *sql.DB, name, startCmd, buildCmd, workDir string, port int, logPath string, repoURL, branch sql.NullString) (*App, error) {
	id := uuid.New().String()
	_, err := db.Exec(
		`INSERT INTO apps (id, name, repo_url, branch, port, start_cmd, build_cmd, work_dir, status, log_path) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'stopped', ?)`,
		id, name, repoURL, branch, port, startCmd, buildCmd, workDir, logPath,
	)
	if err != nil {
		return nil, err
	}
	return GetApp(db, id)
}

func SetWebhookSecret(db *sql.DB, id, secret string) error {
	_, err := db.Exec(`UPDATE apps SET webhook_secret = ? WHERE id = ?`, secret, id)
	return err
}

func SetHealthPath(db *sql.DB, id, path string) error {
	_, err := db.Exec(`UPDATE apps SET health_path = ? WHERE id = ?`, path, id)
	return err
}

func SetActivePort(db *sql.DB, id string, port int) error {
	_, err := db.Exec(`UPDATE apps SET active_port = ? WHERE id = ?`, port, id)
	return err
}

func UpdateAppStatus(db *sql.DB, id, status string, pid sql.NullInt64) error {
	_, err := db.Exec(`UPDATE apps SET status = ?, pid = ? WHERE id = ?`, status, pid, id)
	return err
}

func DeleteApp(db *sql.DB, id string) error {
	_, err := db.Exec(`DELETE FROM apps WHERE id = ?`, id)
	return err
}

func UpdateApp(db *sql.DB, id, name, startCmd, buildCmd, workDir string, port int, logPath string, repoURL, branch sql.NullString) error {
	_, err := db.Exec(
		`UPDATE apps SET name = ?, start_cmd = ?, build_cmd = ?, work_dir = ?, port = ?, log_path = ?, repo_url = ?, branch = ? WHERE id = ?`,
		name, startCmd, buildCmd, workDir, port, logPath, repoURL, branch, id,
	)
	return err
}

type Env struct {
	ID    string
	AppID string
	Key   string
	Value string
}

func ListEnvs(db *sql.DB, appID string) ([]Env, error) {
	rows, err := db.Query(`SELECT id, app_id, key, value FROM envs WHERE app_id = ?`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var envs []Env
	for rows.Next() {
		var e Env
		if err := rows.Scan(&e.ID, &e.AppID, &e.Key, &e.Value); err != nil {
			return nil, err
		}
		envs = append(envs, e)
	}
	return envs, rows.Err()
}

func ReplaceEnvs(db *sql.DB, appID string, envs []Env) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM envs WHERE app_id = ?`, appID); err != nil {
		return err
	}

	for _, e := range envs {
		id := uuid.New().String()
		if _, err := tx.Exec(`INSERT INTO envs (id, app_id, key, value) VALUES (?, ?, ?, ?)`, id, appID, e.Key, e.Value); err != nil {
			return err
		}
	}

	return tx.Commit()
}

type Deployment struct {
	ID          string
	AppID       string
	TriggeredBy string
	Status      string
	Detail      string
	CommitSHA   string
	CommitMsg   string
	Log         string
	StartedAt   string
	FinishedAt  sql.NullString
}

func InsertDeployment(db *sql.DB, appID, triggeredBy string) (string, error) {
	id := uuid.New().String()
	_, err := db.Exec(
		`INSERT INTO deployments (id, app_id, triggered_by, status) VALUES (?, ?, ?, 'running')`,
		id, appID, triggeredBy,
	)
	return id, err
}

func FinishDeployment(db *sql.DB, id, status, detail string) error {
	_, err := db.Exec(
		`UPDATE deployments SET status = ?, detail = ?, finished_at = CURRENT_TIMESTAMP WHERE id = ?`,
		status, detail, id,
	)
	return err
}

func SetDeploymentCommit(db *sql.DB, id, sha, msg string) error {
	_, err := db.Exec(`UPDATE deployments SET commit_sha = ?, commit_msg = ? WHERE id = ?`, sha, msg, id)
	return err
}

/*
SetRunningDeployment records which deployment's code an app was just
started from: the newest one that got as far as updating the code. That can
be a deployment that failed, when its code only needed a variable set.
*/
func SetRunningDeployment(db *sql.DB, appID string) error {
	_, err := db.Exec(
		`UPDATE apps SET running_deployment = COALESCE((
			SELECT d.id FROM deployments d
			WHERE d.app_id = apps.id AND (d.commit_sha != '' OR COALESCE(apps.repo_url, '') = '')
			ORDER BY d.started_at DESC, d.rowid DESC LIMIT 1), '')
		 WHERE id = ?`, appID)
	return err
}

func ListDeployments(db *sql.DB, appID string, limit int) ([]Deployment, error) {
	rows, err := db.Query(
		`SELECT id, app_id, triggered_by, status, detail, commit_sha, commit_msg, started_at, finished_at FROM deployments WHERE app_id = ? ORDER BY started_at DESC, rowid DESC LIMIT ?`,
		appID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var deps []Deployment
	for rows.Next() {
		var d Deployment
		if err := rows.Scan(&d.ID, &d.AppID, &d.TriggeredBy, &d.Status, &d.Detail, &d.CommitSHA, &d.CommitMsg, &d.StartedAt, &d.FinishedAt); err != nil {
			return nil, err
		}
		deps = append(deps, d)
	}
	return deps, rows.Err()
}

// RecentDeployment is a deployment with the name of its app.
type RecentDeployment struct {
	Deployment
	AppName string
}

// ListRecentDeployments returns the newest deployments across all apps.
func ListRecentDeployments(db *sql.DB, limit int) ([]RecentDeployment, error) {
	rows, err := db.Query(
		`SELECT d.id, d.app_id, a.name, d.triggered_by, d.status, d.detail, d.commit_sha, d.commit_msg, d.started_at, d.finished_at
		 FROM deployments d JOIN apps a ON a.id = d.app_id ORDER BY d.started_at DESC, d.rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var deps []RecentDeployment
	for rows.Next() {
		var d RecentDeployment
		if err := rows.Scan(&d.ID, &d.AppID, &d.AppName, &d.TriggeredBy, &d.Status, &d.Detail, &d.CommitSHA, &d.CommitMsg, &d.StartedAt, &d.FinishedAt); err != nil {
			return nil, err
		}
		deps = append(deps, d)
	}
	return deps, rows.Err()
}

/*
LastGoodDeployment is the version to go back to when the current one is
broken: the newest successful deployment of a different commit than the
one deployed last. Nil when there is none.
*/
func LastGoodDeployment(db *sql.DB, appID string) (*Deployment, error) {
	deps, err := ListDeployments(db, appID, 100)
	if err != nil || len(deps) == 0 {
		return nil, err
	}
	for i := range deps {
		if d := &deps[i]; d.Status == "success" && d.CommitSHA != "" && d.CommitSHA != deps[0].CommitSHA {
			return d, nil
		}
	}
	return nil, nil
}

// LatestDeployment returns the newest deployment for an app, or nil
// when the app has never been deployed.
func LatestDeployment(db *sql.DB, appID string) (*Deployment, error) {
	deps, err := ListDeployments(db, appID, 1)
	if err != nil || len(deps) == 0 {
		return nil, err
	}
	return &deps[0], nil
}

// GetDeployment fetches one deployment scoped to an app, including the
// stored deploy log (which ListDeployments deliberately omits to keep
// list payloads small).
func GetDeployment(db *sql.DB, appID, depID string) (*Deployment, error) {
	var d Deployment
	err := db.QueryRow(
		`SELECT id, app_id, triggered_by, status, detail, commit_sha, commit_msg, log, started_at, finished_at
		 FROM deployments WHERE id = ? AND app_id = ?`,
		depID, appID,
	).Scan(&d.ID, &d.AppID, &d.TriggeredBy, &d.Status, &d.Detail, &d.CommitSHA, &d.CommitMsg, &d.Log, &d.StartedAt, &d.FinishedAt)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func SetDeploymentLog(db *sql.DB, id, log string) error {
	_, err := db.Exec(`UPDATE deployments SET log = ? WHERE id = ?`, log, id)
	return err
}

type Domain struct {
	ID        string
	AppID     string
	Domain    string
	CreatedAt string
}

func ListDomains(db *sql.DB, appID string) ([]Domain, error) {
	rows, err := db.Query(`SELECT id, app_id, domain, created_at FROM domains WHERE app_id = ?`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var domains []Domain
	for rows.Next() {
		var d Domain
		if err := rows.Scan(&d.ID, &d.AppID, &d.Domain, &d.CreatedAt); err != nil {
			return nil, err
		}
		domains = append(domains, d)
	}
	return domains, rows.Err()
}

func InsertDomain(db *sql.DB, appID, domain string) (*Domain, error) {
	id := uuid.New().String()
	_, err := db.Exec(
		`INSERT INTO domains (id, app_id, domain) VALUES (?, ?, ?)`,
		id, appID, domain,
	)
	if err != nil {
		return nil, err
	}
	var d Domain
	err = db.QueryRow(`SELECT id, app_id, domain, created_at FROM domains WHERE id = ?`, id).
		Scan(&d.ID, &d.AppID, &d.Domain, &d.CreatedAt)
	return &d, err
}

func DeleteDomain(db *sql.DB, id string) error {
	_, err := db.Exec(`DELETE FROM domains WHERE id = ?`, id)
	return err
}

func GetDomainByName(db *sql.DB, domain string) (*Domain, error) {
	var d Domain
	err := db.QueryRow(`SELECT id, app_id, domain, created_at FROM domains WHERE domain = ?`, domain).
		Scan(&d.ID, &d.AppID, &d.Domain, &d.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

type APIToken struct {
	ID        string
	Name      string
	Hash      string
	Scope     string
	CreatedAt string
	LastUsed  sql.NullString
}

func InsertAPIToken(db *sql.DB, name, hash, scope string) (*APIToken, error) {
	id := uuid.New().String()
	_, err := db.Exec(
		`INSERT INTO api_tokens (id, name, hash, scope) VALUES (?, ?, ?, ?)`,
		id, name, hash, scope,
	)
	if err != nil {
		return nil, err
	}
	var t APIToken
	err = db.QueryRow(`SELECT id, name, hash, scope, created_at, last_used FROM api_tokens WHERE id = ?`, id).
		Scan(&t.ID, &t.Name, &t.Hash, &t.Scope, &t.CreatedAt, &t.LastUsed)
	return &t, err
}

func ListAPITokens(db *sql.DB) ([]APIToken, error) {
	rows, err := db.Query(`SELECT id, name, hash, scope, created_at, last_used FROM api_tokens ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tokens []APIToken
	for rows.Next() {
		var t APIToken
		if err := rows.Scan(&t.ID, &t.Name, &t.Hash, &t.Scope, &t.CreatedAt, &t.LastUsed); err != nil {
			return nil, err
		}
		tokens = append(tokens, t)
	}
	return tokens, rows.Err()
}

func DeleteAPIToken(db *sql.DB, id string) error {
	_, err := db.Exec(`DELETE FROM api_tokens WHERE id = ?`, id)
	return err
}

func GetAPITokenByHash(db *sql.DB, hash string) (*APIToken, error) {
	var t APIToken
	err := db.QueryRow(`SELECT id, name, hash, scope, created_at, last_used FROM api_tokens WHERE hash = ?`, hash).
		Scan(&t.ID, &t.Name, &t.Hash, &t.Scope, &t.CreatedAt, &t.LastUsed)
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(`UPDATE api_tokens SET last_used = CURRENT_TIMESTAMP WHERE id = ?`, t.ID)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func ListAllDomains(db *sql.DB) ([]Domain, error) {
	rows, err := db.Query(`SELECT id, app_id, domain, created_at FROM domains`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var domains []Domain
	for rows.Next() {
		var d Domain
		if err := rows.Scan(&d.ID, &d.AppID, &d.Domain, &d.CreatedAt); err != nil {
			return nil, err
		}
		domains = append(domains, d)
	}
	return domains, rows.Err()
}
