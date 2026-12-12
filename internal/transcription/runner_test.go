package transcription

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/galgame-workshop/internal/schema"
	"github.com/future-props-lab/galgame-workshop/internal/storage"
)

type fakeCore struct {
	mu                                                              sync.Mutex
	uploads, submits, reads                                         int
	unknownSubmit, hideTask, unknownUpload, unreadableTask, revoked bool
	resource                                                        *protocol.Resource
	task                                                            *protocol.Task
	onSubmit                                                        func()
	sessionID                                                       string
}

func (*fakeCore) ApplicationID() string { return "dsh-galgame-workshop" }
func (*fakeCore) Exchange(context.Context, string) (client.Credentials, error) {
	return client.Credentials{}, errors.New("unused")
}
func (c *fakeCore) Revoke(context.Context, string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.revoked = true
	return nil
}
func (c *fakeCore) Introspect(context.Context, string) (client.Session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.revoked {
		return client.Session{}, &client.Error{Status: 401, Code: "unauthorized", Detail: "Synthetic revoked"}
	}
	id := c.sessionID
	if id == "" {
		id = "generated-session-id"
	}
	return client.Session{Account: protocol.Account{ID: "canonical", Role: "user", Active: true}, ID: id, Expires: time.Now().Add(time.Hour).Unix()}, nil
}
func (*fakeCore) Directory(context.Context, string, []string, []string) (client.Directory, error) {
	return client.Directory{Caller: client.DirectoryCaller{DirectoryAccount: client.DirectoryAccount{ID: "canonical", Active: true}, PlatformRole: "user"}, Profiles: []client.DirectoryAccount{}}, nil
}
func (c *fakeCore) PutResource(_ context.Context, _ string, name, mime string, content []byte) (protocol.Resource, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.uploads++
	sum := sha256.Sum256(content)
	resource := protocol.Resource{ID: "generated-resource", ApplicationID: c.ApplicationID(), Name: name, MIMEType: mime, ByteSize: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}
	c.resource = &resource
	if c.unknownUpload {
		return protocol.Resource{}, context.DeadlineExceeded
	}
	return resource, nil
}
func (c *fakeCore) FindResource(context.Context, string, string, string, string, int64) (*protocol.Resource, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.resource, nil
}
func (c *fakeCore) Submit(_ context.Context, _ string, request protocol.Execution) (protocol.Task, error) {
	c.mu.Lock()
	c.submits++
	if err := request.Normalize(); err != nil {
		c.mu.Unlock()
		return protocol.Task{}, err
	}
	task := protocol.Task{ID: "generated-core-task", Request: request, Status: "completed", Text: "  Generated recognition　", Outcome: &protocol.TaskOutcome{Status: "completed", Result: json.RawMessage(`{"text":"  Generated recognition　","segments":[]}`)}}
	c.task = &task
	callback := c.onSubmit
	unknown := c.unknownSubmit
	c.mu.Unlock()
	if callback != nil {
		callback()
	}
	if unknown {
		return protocol.Task{}, context.DeadlineExceeded
	}
	return task, nil
}
func (c *fakeCore) FindTask(context.Context, string, string, string) (*protocol.Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hideTask {
		return nil, nil
	}
	return c.task, nil
}
func (c *fakeCore) Task(context.Context, string, string) (protocol.Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads++
	if c.unreadableTask || c.task == nil {
		return protocol.Task{}, errors.New("Synthetic task unavailable")
	}
	return *c.task, nil
}
func (c *fakeCore) CancelTask(context.Context, string, string) (protocol.Task, error) {
	return protocol.Task{}, errors.New("unused")
}

func fixture(t *testing.T) (*Runner, *sql.DB, *storage.Store, storage.Project, storage.ASRTask, *fakeCore) {
	t.Helper()
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := schema.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(ctx, root, "galgame")
	if err != nil {
		t.Fatal(err)
	}
	adb, err := schema.Open(ctx, root, "assets")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close(); adb.Close() })
	files, err := assets.New(ctx, adb, filepath.Join(root, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	business, err := storage.New(ctx, db, files)
	if err != nil {
		t.Fatal(err)
	}
	project, err := business.Create(ctx, "owner", "", "Generated project", context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	_, err = business.PatchASRSettings(ctx, "owner", project.ID, storage.ASRSettingsPatch{Model: json.RawMessage(`"generated-model"`)}, func(context.Context, string) (bool, error) { return true, nil }, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adb.Exec("INSERT INTO visual_assets(id,owner_user_id,galgame_project_id,original_filename,display_name,storage_key,storage_version,media_kind,mime_type,byte_size,revision,created_at,updated_at) VALUES('voice','owner',?,'Generated.wav','Generated','original',2,'audio','audio/wav',3,0,'2026-01-01','2026-01-01')", project.ID); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "assets", "accounts", "owner", "applications", "galgame-workshop", "projects", project.ID, "assets")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "original"), []byte("raw"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy,transcript_status,transcript_revision,transcript_segments,updated_at) VALUES('voice',?,'voice','voice/Generated.wav','auto','pending',0,'[]','2026-01-01')", project.ID); err != nil {
		t.Fatal(err)
	}
	proof := apphost.JobAuthorization{AccountID: "canonical", OwnerID: "owner", Role: "user", SessionID: "generated-session-id"}
	plan := storage.ASRModelPlan{SettingsRevision: 1, ModelID: "generated-model", ProviderID: "provider", ProviderName: "Generated provider", ConnectionID: "provider", Model: "generated-asr", ByteLimit: 10 << 20, Language: "auto"}
	tasks, err := business.EnqueueASR(ctx, "owner", project.ID, storage.ASRCreate{}, plan, proof, "synthetic-token", func(context.Context) error { return nil })
	if err != nil || len(tasks) != 1 {
		t.Fatal(err)
	}
	calls, err := dispatch.Attach(ctx, db, "galgame")
	if err != nil {
		t.Fatal(err)
	}
	core := &fakeCore{}
	return &Runner{Business: business, Dispatch: calls, Core: core}, db, business, project, tasks[0], core
}

func TestASRRunnerReconcilesUncertainSubmitWithoutRepeatingUploadOrModel(t *testing.T) {
	r, _, business, p, task, core := fixture(t)
	ctx := context.Background()
	core.unknownSubmit = true
	if err := r.Process(ctx, "owner", task.ID); err == nil {
		t.Fatal("uncertain submission was hidden")
	}
	if err := r.Process(ctx, "owner", task.ID); err != nil {
		t.Fatal(err)
	}
	if core.submits != 1 || core.uploads != 1 {
		t.Fatal("uncertain attempt was repeated", core.submits, core.uploads)
	}
	history, err := business.ASRHistory(ctx, "owner", p.ID)
	if err != nil || len(history) != 1 || history[0].Status != "completed" || history[0].Text == nil {
		t.Fatal("known result did not settle", err)
	}
	catalog, err := business.Catalog(ctx, "owner", p.ID, "")
	if err != nil || catalog[0].Transcript == nil || *catalog[0].Transcript != "Generated recognition" || catalog[0].TranscriptRevision != 1 {
		t.Fatal("transcript projection mismatch", err)
	}
}
func TestASRUnknownTaskIsOnlyQueriedAndLegacyAssertionsAreNeverExecuted(t *testing.T) {
	r, db, business, p, task, core := fixture(t)
	ctx := context.Background()
	core.unknownSubmit = true
	core.hideTask = true
	for range 3 {
		if err := r.Process(ctx, "owner", task.ID); err == nil {
			t.Fatal("unknown submission was treated as known")
		}
	}
	if core.submits != 1 || core.uploads != 1 {
		t.Fatal("unknown attempt was reissued")
	}
	history, _ := business.ASRHistory(ctx, "owner", p.ID)
	if history[0].Status != "running" || history[0].Error == nil || !strings.Contains(*history[0].Error, "尚待核对") {
		t.Fatal("unknown outcome was discarded")
	}
	if _, err := db.Exec("UPDATE galgame_asr_dispatches SET assertion='legacy-assertion' WHERE task_id=?", task.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if core.submits != 1 {
		t.Fatal("legacy assertion reached Core execution")
	}
}
func TestASRReceivedOutcomeSurvivesBusinessFailureAndLaterManualEditWins(t *testing.T) {
	r, db, business, p, task, core := fixture(t)
	ctx := context.Background()
	if _, err := db.Exec("CREATE TRIGGER synthetic_asr_projection_failure BEFORE UPDATE ON galgame_asset_metadata WHEN NEW.transcript_source='asr' BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if err := r.Process(ctx, "owner", task.ID); err == nil {
		t.Fatal("failed projection returned success")
	}
	record, err := r.Dispatch.Get(ctx, "owner", task.ID)
	if err != nil || record.Status != "completed" || len(record.Envelope.Value) == 0 {
		t.Fatal("known result was lost before projection", err)
	}
	if _, err := db.Exec("DROP TRIGGER synthetic_asr_projection_failure"); err != nil {
		t.Fatal(err)
	}
	if _, err := business.PatchTranscript(ctx, "owner", p.ID, "voice", storage.TranscriptEdit{Text: "Later manual edit"}); err != nil {
		t.Fatal(err)
	}
	core.unreadableTask = true
	reads := core.reads
	reopened := &Runner{Business: business, Dispatch: r.Dispatch, Core: core}
	if err := reopened.Process(ctx, "owner", task.ID); err != nil {
		t.Fatal(err)
	}
	if core.submits != 1 || core.reads != reads {
		t.Fatal("recovery reissued or depended on an already retained result")
	}
	catalog, err := business.Catalog(ctx, "owner", p.ID, "")
	if err != nil || catalog[0].Transcript == nil || *catalog[0].Transcript != "Later manual edit" || catalog[0].TranscriptRevision != 1 || catalog[0].TranscriptSource == nil || *catalog[0].TranscriptSource != "manual" {
		t.Fatal("late ASR result overwrote manual edit", err)
	}
}

func TestExplicitASRReadmissionRefreshesSessionButNeverReissuesUnknownAttempt(t *testing.T) {
	r, _, business, p, task, core := fixture(t)
	ctx := context.Background()
	core.unknownSubmit = true
	core.hideTask = true
	if err := r.Process(ctx, "owner", task.ID); err == nil {
		t.Fatal("unknown submit was hidden")
	}
	core.revoked = true
	if err := r.Process(ctx, "owner", task.ID); err == nil {
		t.Fatal("revoked session kept executing")
	}
	core.revoked = false
	core.sessionID = "replacement-session"
	core.hideTask = false
	proof := apphost.JobAuthorization{AccountID: "canonical", OwnerID: "owner", Role: "user", SessionID: "replacement-session"}
	plan := storage.ASRModelPlan{SettingsRevision: 1, ModelID: "generated-model", ProviderID: "provider", ProviderName: "Generated provider", ConnectionID: "provider", Model: "generated-asr", ByteLimit: 10 << 20, Language: "auto"}
	tasks, err := business.EnqueueASR(ctx, "owner", p.ID, storage.ASRCreate{}, plan, proof, "replacement-token", func(context.Context) error { return nil })
	if err != nil || len(tasks) != 1 || tasks[0].ID != task.ID {
		t.Fatal("readmission replaced original job", err)
	}
	if err := r.Process(ctx, "owner", task.ID); err != nil {
		t.Fatal(err)
	}
	if core.submits != 1 || core.uploads != 1 {
		t.Fatal("new authorization reissued an uncertain request")
	}
	history, err := business.ASRHistory(ctx, "owner", p.ID)
	if err != nil || history[0].Status != "completed" || history[0].Error != nil {
		t.Fatal("readmission did not reconcile original result", err)
	}
}
