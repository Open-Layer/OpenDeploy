package api

import (
	"context"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/backups"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/servers"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// BackupPlace is where copies go.
type BackupPlace struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Kind        string    `json:"kind" enum:"ssh,rsync,folder,s3" doc:"Another server over SSH, a service of rsync, a folder of the server, or a storage that speaks S3."`
	Server      int64     `json:"server" doc:"The only server that can use it, or zero when all of them can."`
	Address     string    `json:"address" doc:"The other server, or the address of the storage."`
	Port        int       `json:"port"`
	Username    string    `json:"username" doc:"The user, or the public one of the two keys of the storage. The API never returns the password."`
	Area        string    `json:"area" doc:"The module of rsync, or the bucket."`
	Region      string    `json:"region"`
	Path        string    `json:"path"`
	Flags       []string  `json:"flags" doc:"What the requests to a storage of S3 also have."`
	PublicKey   string    `json:"publicKey" doc:"The line that the other server has in ~/.ssh/authorized_keys. Only for SSH."`
	Fingerprint string    `json:"fingerprint" doc:"The one of the other server. Only for SSH."`
	Owners      string    `json:"owners" enum:"real,saved,lost" doc:"Always real since v1.1.0: a copy is an archive, which keeps the owner of each file in every place."`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// BackupPlaceFields is a place that somebody writes.
type BackupPlaceFields struct {
	Name        string   `json:"name" minLength:"1" maxLength:"64" example:"NAS"`
	Kind        string   `json:"kind" enum:"ssh,rsync,folder,s3" doc:"It cannot change later, nor the module, the bucket and the folder: the copies are there."`
	Server      int64    `json:"server,omitempty" minimum:"0" doc:"The only server that can use it. Zero is every server. A folder needs one."`
	Address     string   `json:"address,omitempty" maxLength:"255" example:"backups.example.com" doc:"For S3, as https://s3.eu-west-1.amazonaws.com."`
	Port        int      `json:"port,omitempty" minimum:"0" maximum:"65535" doc:"Without it, 22 for SSH and 873 for rsync."`
	Username    string   `json:"username,omitempty" maxLength:"256" doc:"The user, or the public one of the two keys of the storage."`
	Area        string   `json:"area,omitempty" maxLength:"64" doc:"The module of rsync, or the bucket."`
	Region      string   `json:"region,omitempty" maxLength:"64" example:"eu-west-1" doc:"Only for S3. Without it, us-east-1."`
	Path        string   `json:"path,omitempty" maxLength:"512" example:"/backups" doc:"The folder. In another server, one that does not start with / is inside of the one of the user."`
	Flags       []string `json:"flags,omitempty" maxItems:"20" example:"--s3-storage-class STANDARD_IA" doc:"Only for S3. Some flags of rclone, as people know them: --s3-storage-class, --s3-acl, --s3-server-side-encryption, --s3-sse-kms-key-id, --s3-force-path-style, --s3-requester-pays, --s3-chunk-size, --header and --header-upload. The panel does not run rclone."`
	Secret      string   `json:"secret,omitempty" maxLength:"1024" format:"password" doc:"The password of rsync, or the secret one of the two keys of the storage. Without it, a place that exists keeps its own, if it is for the same address and user."`
	Key         string   `json:"key,omitempty" maxLength:"64" doc:"The key that backupPlaces.createKey returned. Only for a new place of SSH, or to change its key."`
	Fingerprint string   `json:"fingerprint,omitempty" maxLength:"128" doc:"The one that backupPlaces.check returned. Without it, or with another one, a place of SSH is not stored."`
}

// BackupPlaceCheck is a place to try.
type BackupPlaceCheck struct {
	ID int64 `json:"id,omitempty" minimum:"0" doc:"A stored place, to try it with these changes."`
	BackupPlaceFields
}

// BackupPlaceFound is what the test of a place says.
type BackupPlaceFound struct {
	Fingerprint string `json:"fingerprint" doc:"The one of the other server. Only for SSH."`
	Owners      string `json:"owners" enum:"real,saved,lost" doc:"Always real since v1.1.0."`
}

// BackupPlaceKey is the key of a new place of SSH.
type BackupPlaceKey struct {
	Key  string `json:"key" doc:"Its name, for the place. The panel keeps it for two hours."`
	Line string `json:"line" doc:"What the other server needs in the file ~/.ssh/authorized_keys of the user."`
}

// BackupPlaceName is a place that a backup of the server can use.
type BackupPlaceName struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind" enum:"ssh,rsync,folder,s3"`
	Owners string `json:"owners" enum:"real,saved,lost" doc:"Always real since v1.1.0."`
}

// BackupFields is a backup that somebody writes.
type BackupFields struct {
	Name      string   `json:"name" minLength:"1" maxLength:"64" example:"Every night"`
	Kind      string   `json:"kind" enum:"volumes,stack,server,panel" doc:"Some volumes, a stack with its volumes and its file, everything that the server has, or the panel itself. The last two need the permission host.access."`
	Stack     string   `json:"stack,omitempty" maxLength:"63"`
	Volumes   []string `json:"volumes,omitempty" maxItems:"200"`
	Places    []int64  `json:"places" minItems:"1" maxItems:"10" doc:"Where the copies go. Each one has its own copy."`
	Mode      string   `json:"mode" enum:"versions,mirror" doc:"With versions, the place has the last ones, and each one is complete. With mirror, it only has the last one."`
	Keep      int      `json:"keep,omitempty" minimum:"0" maximum:"1000" doc:"How many copies stay. Only for versions."`
	Exclude   []string `json:"exclude,omitempty" maxItems:"50" example:"*.log" doc:"What is not copied. With / at the start, a pattern is only for the main folder. With / at the end, it is what a folder has."`
	Bandwidth int      `json:"bandwidth,omitempty" minimum:"0" maximum:"10485760" doc:"It does nothing since v1.1.0: there is no limit."`
	Compress  bool     `json:"compress,omitempty" doc:"It does nothing since v1.1.0: each copy is an archive that is always compressed."`
	Stop      bool     `json:"stop,omitempty" doc:"Stops the containers that use the volumes while the last part of the copy runs. A database needs it."`
	Enabled   bool     `json:"enabled" doc:"Whether it runs alone."`
	Schedule  string   `json:"schedule,omitempty" maxLength:"256" example:"0 0 * * *" doc:"When it runs, as a line of cron with five fields, in UTC. Without it, the fields after it say when, as in v1.0.0. In an answer, it is empty when it only runs by hand."`
	Every     string   `json:"every,omitempty" enum:",hour,day,week,month,cron" doc:"Empty is only by hand, and cron is what schedule says."`
	Minute    int      `json:"minute,omitempty" minimum:"0" maximum:"59"`
	Hour      int      `json:"hour,omitempty" minimum:"0" maximum:"23"`
	Weekday   int      `json:"weekday,omitempty" minimum:"0" maximum:"6" doc:"Zero is Sunday."`
	Day       int      `json:"day,omitempty" minimum:"0" maximum:"31" doc:"The one of the month. A month without it uses its last one."`
	Zone      string   `json:"zone,omitempty" maxLength:"64" example:"America/Mexico_City" doc:"The time zone of the hour. Without it, UTC."`
}

// Backup is what is copied from a server, where it goes and when.
type Backup struct {
	ID int64 `json:"id"`
	BackupFields
	Folder    string     `json:"folder" doc:"The one of its copies, in every place."`
	Protected bool       `json:"protected" doc:"Whether it has something of who has access to the server. Then it needs the permission host.access."`
	NextAt    *time.Time `json:"nextAt"`
	Last      *BackupRun `json:"last" doc:"Its last copy, or nothing."`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// BackupProgress is how a copy that runs goes.
type BackupProgress struct {
	Phase   string `json:"phase" enum:"preparing,copying,stopped,sending,finishing,restoring,deploying" doc:"With stopped, the applications are stopped while it copies. With sending, the archive goes to its place, or comes from it."`
	Done    int64  `json:"done" doc:"The bytes that are ready."`
	Percent int    `json:"percent" doc:"From 0 to 100, or -1 when nobody knows."`
}

// BackupVolume is a volume of a copy.
type BackupVolume struct {
	Name      string `json:"name"`
	Protected bool   `json:"protected" doc:"Whether only who has the permission host.access can restore it."`
}

// BackupTarget is a volume that comes back.
type BackupTarget struct {
	Volume string `json:"volume" minLength:"1" maxLength:"255"`
	As     string `json:"as,omitempty" maxLength:"255" doc:"Another name for it. Without it, the copy takes the place of what the volume has."`
}

// BackupRun is a copy in a place, or a restoration.
type BackupRun struct {
	ID         int64           `json:"id"`
	Action     string          `json:"action" enum:"copy,restore"`
	Backup     int64           `json:"backup" doc:"Zero when somebody deleted it, or when the copy is one that somebody found in a place."`
	Place      int64           `json:"place" doc:"Zero when somebody deleted it."`
	BackupName string          `json:"backupName"`
	PlaceName  string          `json:"placeName"`
	Folder     string          `json:"folder" doc:"Where the place has it: the folder of the backup, and the one of the copy."`
	Kind       string          `json:"kind" enum:"volumes,stack,server,panel"`
	Origin     string          `json:"origin" enum:"person,schedule,search" doc:"With search, somebody found it in the place."`
	User       string          `json:"user" doc:"The email of who asked for it."`
	State      string          `json:"state" enum:"waiting,running,done,failed,canceled"`
	Kept       bool            `json:"kept" doc:"Whether the place still has it. It can be restored when it also ended well."`
	Protected  bool            `json:"protected" doc:"Whether it needs the permission host.access."`
	Problem    string          `json:"problem" doc:"Why it failed. A copy that ended well can also have one, about what came after it."`
	Detail     string          `json:"detail" doc:"What tar, rsync or the storage said. Only for who has the permission backups.manage, and for a protected one also host.access."`
	Incomplete bool            `json:"incomplete" doc:"Whether a restoration ended in the middle. Its volumes have a part of the copy, and their applications stay stopped."`
	Size       int64           `json:"size" doc:"The bytes of the data."`
	Sent       int64           `json:"sent" doc:"The bytes of its archive, which is what it uses in its place."`
	Volumes    []BackupVolume  `json:"volumes" doc:"What the copy has."`
	Stacks     []string        `json:"stacks" doc:"The stacks that the copy can create again."`
	FromGit    []string        `json:"fromGit" doc:"The stacks whose code is in Git: they are created again from there."`
	Targets    []BackupTarget  `json:"targets" doc:"What a restoration writes."`
	Stack      string          `json:"stack" doc:"The stack that a restoration creates again."`
	Progress   *BackupProgress `json:"progress"`
	CreatedAt  time.Time       `json:"createdAt"`
	StartedAt  *time.Time      `json:"startedAt"`
	EndedAt    *time.Time      `json:"finishedAt"`
}

// BackupRestore is what somebody wants back of a copy.
type BackupRestore struct {
	Volumes []BackupTarget `json:"volumes,omitempty" maxItems:"200" doc:"The panel stops the containers that use them, and starts them again."`
	Stack   string         `json:"stack,omitempty" maxLength:"63" doc:"The stack to create again, with the file of the copy. It cannot exist."`
	// The name is the one that the stacks have.
	AllowHostAccess bool `json:"allowHostAccess,omitempty" doc:"Lets the stack of a copy that somebody found in a place have access to the server. Whoever writes in that place could have changed its file."`
}

// BackupState says whether the copies of a server can run.
type BackupState struct {
	Moved bool `json:"moved" doc:"Whether the Docker of the server is not the one of the last copies, as when somebody brings the panel back in a new server. No copy runs until somebody says that the server has its data."`
}

// BackupsFound says how many copies the panel found in a place.
type BackupsFound struct {
	Found int `json:"found" doc:"The ones that the panel did not know. They are in the history."`
}

type backupInput struct {
	ID int64 `path:"id" doc:"The identifier of the backup."`
}

type backupRunInput struct {
	ID int64 `path:"id" doc:"The identifier of the copy or of the restoration."`
}

type backupPlaceInput struct {
	ID int64 `path:"id" doc:"The identifier of the place."`
}

func backupPlaceOf(p store.BackupPlace) BackupPlace {
	return BackupPlace{
		ID: p.ID, Name: p.Name, Kind: p.Kind, Server: p.Server, Address: p.Address, Port: p.Port, Username: p.Username, Area: p.Area, Region: p.Region, Path: p.Path,
		Flags: list(p.Flags), PublicKey: p.Public, Fingerprint: backups.Fingerprint(p), Owners: ownersKept, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

// ownersKept is how every place keeps the owner of each file.
const ownersKept = "real"

func placeDraftOf(in BackupPlaceFields) backups.PlaceDraft {
	return backups.PlaceDraft{
		Name: in.Name, Kind: in.Kind, Server: in.Server, Address: in.Address, Port: in.Port, Username: in.Username, Area: in.Area, Region: in.Region, Path: in.Path,
		Flags: in.Flags, Secret: in.Secret, Key: in.Key, Fingerprint: in.Fingerprint,
	}
}

func planDraftOf(in BackupFields) backups.PlanDraft {
	return backups.PlanDraft{
		Name: in.Name, Kind: in.Kind, Stack: in.Stack, Volumes: in.Volumes, Places: in.Places, Mode: in.Mode, Keep: in.Keep, Exclude: in.Exclude,
		Stop: in.Stop, Enabled: in.Enabled, Schedule: in.Schedule, Every: in.Every, Minute: in.Minute, Hour: in.Hour, Weekday: in.Weekday, Day: in.Day, Zone: in.Zone,
	}
}

func backupOf(ctx context.Context, p store.BackupPlan, last *backups.Run) Backup {
	out := Backup{
		ID: p.ID, Folder: p.Folder, Protected: p.HostAccess, NextAt: moment(p.Due), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		BackupFields: BackupFields{
			Name: p.Name, Kind: p.Kind, Stack: p.Stack, Volumes: list(p.Volumes), Places: append([]int64{}, p.Places...), Mode: p.Mode, Keep: p.Keep, Exclude: list(p.Exclude),
			Compress: true, Stop: p.Stop, Enabled: p.Enabled, Schedule: backups.Schedule(p, time.Now()), Every: backups.Every(p), Minute: p.Minute, Hour: p.Hour, Weekday: p.Weekday, Day: p.Day, Zone: p.Zone,
		},
	}
	if last != nil {
		run := backupRunOf(ctx, *last)
		out.Last = &run
	}
	return out
}

func backupRunOf(ctx context.Context, r backups.Run) BackupRun {
	out := BackupRun{
		ID: r.ID, Action: r.Action, Backup: r.Plan, Place: r.Place, BackupName: r.PlanName, PlaceName: r.PlaceName, Folder: r.Folder + "/" + r.Stamp, Kind: r.Kind, Origin: r.Origin,
		User: r.User, State: r.State, Kept: r.Kept, Protected: r.HostAccess, Problem: r.Problem, Incomplete: r.Content.Incomplete, Size: r.Size, Sent: r.Sent,
		Volumes: []BackupVolume{}, Stacks: list(r.Content.Stacks), FromGit: list(r.Content.FromGit), Targets: []BackupTarget{}, Stack: r.Content.Stack,
		CreatedAt: r.CreatedAt, StartedAt: moment(r.StartedAt), EndedAt: moment(r.EndedAt),
	}
	// It can have paths of the place, and names of what a volume has.
	if can(ctx, rbac.BackupsManage) && (!r.HostAccess || can(ctx, rbac.HostAccess)) {
		out.Detail = r.Detail
	}
	for _, v := range r.Content.Volumes {
		out.Volumes = append(out.Volumes, BackupVolume{Name: v.Name, Protected: v.Access || r.Origin == "search"})
	}
	for _, t := range r.Content.Targets {
		out.Targets = append(out.Targets, BackupTarget{Volume: t.Volume, As: t.As})
	}
	if r.Progress != nil {
		out.Progress = &BackupProgress{Phase: r.Progress.Phase, Done: r.Progress.Done, Percent: r.Progress.Percent}
	}
	return out
}

// hidden says that a copy is one that somebody found in a place, and who asks
// cannot use it. It can be of another server, or of another panel.
func hidden(ctx context.Context, r backups.Run) bool {
	return r.Origin == "search" && !can(ctx, rbac.HostAccess)
}

// ExplainBackup turns an error of Docker about a backup into the one that a
// person sees.
func ExplainBackup(err error) error { return dockerError(err, kindVolume) }

const (
	// placeTime is how long the test of a place can take. The first time, the
	// server builds the image of rsync.
	placeTime = 10 * time.Minute
	// copiesTime is how long looking for copies, or deleting one, can take.
	copiesTime = 30 * time.Minute
)

// tester is the server that tries a place: its own one, or the one of the
// panel.
func (deps Dependencies) tester(id int64) (*servers.Server, error) {
	if id == 0 {
		id = store.LocalServer
	}
	server, found := deps.Servers.Get(id)
	if !found {
		return nil, spec.Invalid("server", "not_found", "there is no such server")
	}
	return server, nil
}

func registerBackups(reg *spec.Registry, deps Dependencies) {
	read, manage, places := string(rbac.ResourcesRead), string(rbac.BackupsManage), string(rbac.DestinationsManage)

	spec.Handle(reg, spec.Operation{
		ID: "backupPlaces.list", Method: http.MethodGet, Path: "/backup-places", Tag: tagBackups, Permission: places,
		Summary: "Lists the places where the backups of every server go.",
	}, func(ctx context.Context, _ *struct{}) ([]BackupPlace, error) {
		found, err := deps.Places.List(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]BackupPlace, 0, len(found))
		for _, p := range found {
			out = append(out, backupPlaceOf(p))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backupPlaces.createKey", Method: http.MethodPost, Path: "/backup-places/keys", Tag: tagBackups, Permission: places, ReadOnly: true, Status: http.StatusCreated,
		Summary: "Creates the key of a place of SSH that does not exist yet.",
	}, func(context.Context, *struct{}) (BackupPlaceKey, error) {
		name, line, err := deps.Places.NewKey()
		return BackupPlaceKey{Key: name, Line: line}, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "backupPlaces.check", Method: http.MethodPost, Path: "/backup-places/check", Tag: tagBackups, Permission: places, ReadOnly: true, Timeout: placeTime,
		Summary: "Tries a place, and stores nothing.",
		Description: "The server of the place, or the one of the panel, writes a small file there, reads it and deletes it. " +
			"The first time, the server builds the image of rsync, which takes about a minute.",
	}, func(ctx context.Context, in *struct{ Body BackupPlaceCheck }) (BackupPlaceFound, error) {
		server, err := deps.tester(in.Body.Server)
		if err != nil {
			return BackupPlaceFound{}, err
		}
		found, err := server.Backups.Check(ctx, in.Body.ID, placeDraftOf(in.Body.BackupPlaceFields))
		return BackupPlaceFound{Fingerprint: found.Fingerprint, Owners: ownersKept}, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "backupPlaces.create", Method: http.MethodPost, Path: "/backup-places", Tag: tagBackups, Permission: places, Status: http.StatusCreated, Timeout: placeTime,
		Summary:     "Adds a place for the backups, after trying it.",
		Description: "The copies are not encrypted: whoever reads the place reads everything that they have.",
	}, func(ctx context.Context, in *struct{ Body BackupPlaceFields }) (BackupPlace, error) {
		server, err := deps.tester(in.Body.Server)
		if err != nil {
			return BackupPlace{}, err
		}
		note(ctx, "place", in.Body.Name)
		p, err := server.Backups.SavePlace(ctx, 0, placeDraftOf(in.Body))
		if err != nil {
			return BackupPlace{}, err
		}
		deps.audit(ctx, "backup_place.create", "place", p.Name, "kind", p.Kind)
		return backupPlaceOf(p), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backupPlaces.update", Method: http.MethodPut, Path: "/backup-places/{id}", Tag: tagBackups, Permission: places, Timeout: placeTime,
		Summary: "Changes a place, after trying it.",
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the place."`
		Body BackupPlaceFields
	}) (BackupPlace, error) {
		deps.notePlace(ctx, in.ID)
		if _, err := deps.Places.Get(ctx, in.ID); err != nil {
			return BackupPlace{}, err
		}
		server, err := deps.tester(in.Body.Server)
		if err != nil {
			return BackupPlace{}, err
		}
		p, err := server.Backups.SavePlace(ctx, in.ID, placeDraftOf(in.Body))
		if err != nil {
			return BackupPlace{}, err
		}
		deps.audit(ctx, "backup_place.update", "place", p.Name, "kind", p.Kind)
		return backupPlaceOf(p), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backupPlaces.delete", Method: http.MethodDelete, Path: "/backup-places/{id}", Tag: tagBackups, Permission: places,
		Summary: "Forgets a place that no backup uses. The copies that it has stay there.",
	}, func(ctx context.Context, in *backupPlaceInput) (spec.None, error) {
		name := deps.notePlace(ctx, in.ID)
		if err := deps.Places.Delete(ctx, in.ID); err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "backup_place.delete", "place", name)
		return spec.None{}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backups.places", Method: http.MethodGet, Path: onServer + "/backup-places", Tag: tagBackups, Permission: manage,
		Summary: "Lists the places that a backup of the server can use.",
	}, func(ctx context.Context, _ *struct{}) ([]BackupPlaceName, error) {
		found, err := deps.Places.List(ctx)
		if err != nil {
			return nil, err
		}
		out := []BackupPlaceName{}
		for _, p := range found {
			if p.Server == 0 || p.Server == on(ctx).ID {
				out = append(out, BackupPlaceName{ID: p.ID, Name: p.Name, Kind: p.Kind, Owners: ownersKept})
			}
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backups.search", Method: http.MethodPost, Path: onServer + "/backup-places/{id}/search", Tag: tagBackups, Permission: places, Timeout: copiesTime,
		Summary:     "Looks for copies in a place that the panel does not know.",
		Description: "They can be of another server, or of a panel that does not exist anymore. The history of this server has them after it, and only who has the permission `host.access` can restore them.",
	}, func(ctx context.Context, in *backupPlaceInput) (BackupsFound, error) {
		name := deps.notePlace(ctx, in.ID)
		n, err := on(ctx).Backups.Search(ctx, in.ID)
		if err != nil {
			return BackupsFound{}, err
		}
		deps.audit(ctx, "backup_place.search", "place", name, "found", n)
		return BackupsFound{Found: n}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backups.list", Method: http.MethodGet, Path: onServer + "/backups", Tag: tagBackups, Permission: read,
		Summary: "Lists the backups of the server, with the last copy of each one.",
	}, func(ctx context.Context, _ *struct{}) ([]Backup, error) {
		found, err := on(ctx).Backups.Plans(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]Backup, 0, len(found))
		for _, p := range found {
			out = append(out, backupOf(ctx, p.BackupPlan, p.Last))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backups.create", Method: http.MethodPost, Path: onServer + "/backups", Tag: tagBackups, Permission: manage, Status: http.StatusCreated,
		Summary:     "Adds a backup.",
		Description: "A backup with a volume of a container that has access to the server, or with everything that the server has, needs the permission `host.access` too.",
	}, func(ctx context.Context, in *struct{ Body BackupFields }) (Backup, error) {
		note(ctx, "backup", in.Body.Name)
		p, err := on(ctx).Backups.SetPlan(ctx, 0, planDraftOf(in.Body), can(ctx, rbac.HostAccess))
		if err != nil {
			return Backup{}, err
		}
		deps.audit(ctx, "backup.create", "backup", p.Name, "kind", p.Kind)
		return backupOf(ctx, p, nil), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backups.update", Method: http.MethodPut, Path: onServer + "/backups/{id}", Tag: tagBackups, Permission: manage,
		Summary: "Changes a backup. Its copies stay.",
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the backup."`
		Body BackupFields
	}) (Backup, error) {
		if in.ID < 1 {
			return Backup{}, spec.NotFound("backup.not_found", "there is no such backup")
		}
		note(ctx, "backup", in.Body.Name)
		p, err := on(ctx).Backups.SetPlan(ctx, in.ID, planDraftOf(in.Body), can(ctx, rbac.HostAccess))
		if err != nil {
			return Backup{}, err
		}
		deps.audit(ctx, "backup.update", "backup", p.Name, "kind", p.Kind)
		return backupOf(ctx, p, nil), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backups.delete", Method: http.MethodDelete, Path: onServer + "/backups/{id}", Tag: tagBackups, Permission: manage,
		Summary: "Deletes a backup. Its copies stay in their places and in the history.",
	}, func(ctx context.Context, in *backupInput) (spec.None, error) {
		name := notePlan(ctx, in.ID)
		if err := on(ctx).Backups.DeletePlan(ctx, in.ID, can(ctx, rbac.HostAccess)); err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "backup.delete", "backup", name)
		return spec.None{}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backups.run", Method: http.MethodPost, Path: onServer + "/backups/{id}/run", Tag: tagBackups, Permission: manage, Status: http.StatusAccepted,
		Summary:     "Runs a backup now, once for each of its places.",
		Description: "One runs at a time on each server, and the others wait. `backupRuns.list` says how they go.",
	}, func(ctx context.Context, in *backupInput) ([]BackupRun, error) {
		name := notePlan(ctx, in.ID)
		found, err := on(ctx).Backups.Start(ctx, in.ID, auth.PrincipalFrom(ctx).Email, can(ctx, rbac.HostAccess))
		if err != nil {
			return nil, err
		}
		deps.audit(ctx, "backup.run", "backup", name)
		out := make([]BackupRun, 0, len(found))
		for _, r := range found {
			out = append(out, backupRunOf(ctx, backups.Run{BackupRun: r}))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backups.state", Method: http.MethodGet, Path: onServer + "/backup-state", Tag: tagBackups, Permission: read,
		Summary: "Says whether the copies of the server can run.",
	}, func(ctx context.Context, _ *struct{}) (BackupState, error) {
		moved, err := on(ctx).Backups.Moved(ctx)
		if err != nil {
			return BackupState{}, ExplainBackup(err)
		}
		return BackupState{Moved: moved}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backups.confirmServer", Method: http.MethodPost, Path: onServer + "/backup-state/confirm", Tag: tagBackups, Permission: string(rbac.HostAccess),
		Summary:     "Says that a server that is not the one of the last copies has its data, so the copies run again.",
		Description: "The next copies take the place of the ones that the places have. If the volumes are empty, restore them first.",
	}, func(ctx context.Context, _ *struct{}) (spec.None, error) {
		if err := on(ctx).Backups.Confirm(ctx); err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "backup.confirm_server")
		return spec.None{}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backupRuns.list", Method: http.MethodGet, Path: onServer + "/backup-runs", Tag: tagBackups, Permission: read,
		Summary: "Lists the last copies and restorations of the server, the new ones first.",
	}, func(ctx context.Context, _ *struct{}) ([]BackupRun, error) {
		found, err := on(ctx).Backups.Runs(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]BackupRun, 0, len(found))
		for _, r := range found {
			if !hidden(ctx, r) {
				out = append(out, backupRunOf(ctx, r))
			}
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backupRuns.get", Method: http.MethodGet, Path: onServer + "/backup-runs/{id}", Tag: tagBackups, Permission: read,
		Summary: "Describes a copy or a restoration.",
	}, func(ctx context.Context, in *backupRunInput) (BackupRun, error) {
		found, err := on(ctx).Backups.Run(ctx, in.ID)
		if err == nil && hidden(ctx, found) {
			err = spec.NotFound("backup.no_run", "there is no such copy")
		}
		if err != nil {
			return BackupRun{}, err
		}
		return backupRunOf(ctx, found), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backupRuns.restore", Method: http.MethodPost, Path: onServer + "/backup-runs/{id}/restore", Tag: tagBackups, Permission: manage, Status: http.StatusAccepted,
		Summary: "Brings a copy back.",
		Description: "The copy takes the place of what each volume has, or goes to a volume with another name. " +
			"If it ends in the middle, the volume has only a part of it, its applications stay stopped, and no copy of it runs: restore it again. " +
			"The copy of the panel itself is restored by hand.",
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the copy."`
		Body BackupRestore
	}) (BackupRun, error) {
		request := backups.RestoreRequest{Stack: in.Body.Stack, By: auth.PrincipalFrom(ctx).Email, Access: can(ctx, rbac.HostAccess), StackAccess: in.Body.AllowHostAccess}
		for _, t := range in.Body.Volumes {
			request.Targets = append(request.Targets, backups.Target{Volume: t.Volume, As: t.As})
		}
		name := noteRun(ctx, in.ID)
		run, err := on(ctx).Backups.Restore(ctx, in.ID, request)
		if err != nil {
			return BackupRun{}, err
		}
		deps.audit(ctx, "backup.restore", "backup", name, "copy", in.ID, "volumes", len(request.Targets), "stack", request.Stack)
		return backupRunOf(ctx, backups.Run{BackupRun: run, Content: backups.Content{Targets: request.Targets, Stack: request.Stack}}), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backupRuns.cancel", Method: http.MethodPost, Path: onServer + "/backup-runs/{id}/cancel", Tag: tagBackups, Permission: manage,
		Summary: "Stops a copy or a restoration that runs, or that waits.",
	}, func(ctx context.Context, in *backupRunInput) (spec.None, error) {
		name := noteRun(ctx, in.ID)
		if err := on(ctx).Backups.Cancel(ctx, in.ID, can(ctx, rbac.HostAccess)); err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "backup.cancel", "backup", name, "copy", in.ID)
		return spec.None{}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "backupRuns.delete", Method: http.MethodDelete, Path: onServer + "/backup-runs/{id}", Tag: tagBackups, Permission: manage, Timeout: copiesTime,
		Summary:     "Deletes a copy from its place and from the history.",
		Description: "Deleting a restoration that ended in the middle says that its volumes are good, so their copies run again.",
	}, func(ctx context.Context, in *backupRunInput) (spec.None, error) {
		name := noteRun(ctx, in.ID)
		if err := on(ctx).Backups.Forget(ctx, in.ID, can(ctx, rbac.HostAccess)); err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "backup.delete_copy", "backup", name, "copy", in.ID)
		return spec.None{}, nil
	})
}
