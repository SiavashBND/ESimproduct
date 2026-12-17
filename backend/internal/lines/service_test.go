package lines_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/lines"
	"github.com/siavashbnd/esimproduct/backend/internal/lines/adapter/esim"
	"github.com/siavashbnd/esimproduct/backend/internal/operations"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/testutil"
)

type fx struct {
	svc  *lines.Service
	mock *esim.Mock
	pool *pgxpool.Pool
	q    *dbgen.Queries
	ctx  context.Context
}

func setup(t *testing.T) *fx {
	t.Helper()
	pool := testutil.NewDB(t)
	mock := esim.NewMock()
	svc := lines.NewService(pool, lines.ProviderRegistry{"mock": mock}, audit.NewRecorder(pool), operations.NewStore(pool),
		lines.Options{SyncTimeout: 2 * time.Second, WarnDays: 7}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return &fx{svc: svc, mock: mock, pool: pool, q: dbgen.New(pool), ctx: httpx.WithMeta(context.Background(), &httpx.Meta{RequestID: "t", ActorType: "anonymous"})}
}

func fields(t *testing.T, err error) map[string]string {
	t.Helper()
	var he *httpx.Error
	require.ErrorAs(t, err, &he)
	require.Equal(t, "VALIDATION_ERROR", he.Code, he.Message)
	return he.Details
}

func (f *fx) operator(t *testing.T, name string) dbgen.Operator {
	o, err := f.q.CreateOperator(f.ctx, dbgen.CreateOperatorParams{Name: name, Upper: "ir", MccMnc: ""})
	require.NoError(t, err)
	return o
}

func (f *fx) user(t *testing.T, email string) uuid.UUID {
	u, err := f.q.CreateUser(f.ctx, dbgen.CreateUserParams{FullName: "U", Lower: email, PasswordHash: "x", Status: "active"})
	require.NoError(t, err)
	return u.ID
}

func (f *fx) physical(t *testing.T, msisdn string) lines.Line {
	l, err := f.svc.Create(f.ctx, lines.CreateInput{MSISDN: msisdn, Type: "physical", Status: "active"})
	require.NoError(t, err)
	return l
}

func (f *fx) esimLine(t *testing.T, msisdn, ref string) lines.Line {
	l, err := f.svc.Create(f.ctx, lines.CreateInput{MSISDN: msisdn, ICCID: "8998" + fmt.Sprintf("%015d", len(ref)*7919+int(ref[len(ref)-1])), Type: "esim", Provider: "mock", ProviderRef: ref})
	require.NoError(t, err)
	require.NotNil(t, l.EsimProfileID)
	return l
}

func TestCreateValidation(t *testing.T) {
	f := setup(t)
	_, err := f.svc.Create(f.ctx, lines.CreateInput{Type: "x", Status: "weird"})
	d := fields(t, err)
	for _, k := range []string{"msisdn", "type", "status"} {
		require.Contains(t, d, k)
	}
	_, err = f.svc.Create(f.ctx, lines.CreateInput{MSISDN: "09121234567", ICCID: "12", Type: "physical"})
	d = fields(t, err)
	require.Contains(t, d, "msisdn", "national format without country code is rejected")
	require.Contains(t, d, "iccid")

	_, err = f.svc.Create(f.ctx, lines.CreateInput{MSISDN: "+989121234567", Type: "esim"})
	d = fields(t, err)
	require.Contains(t, d["provider"], "mock")
	require.Contains(t, d, "provider_ref")
	_, err = f.svc.Create(f.ctx, lines.CreateInput{MSISDN: "+989121234567", Type: "physical", Provider: "mock"})
	require.Contains(t, fields(t, err), "provider")

	now := time.Now()
	before := now.Add(-time.Hour)
	_, err = f.svc.Create(f.ctx, lines.CreateInput{MSISDN: "+989121234567", Type: "physical", ActivatedAt: &now, ExpiresAt: &before})
	require.Contains(t, fields(t, err), "expires_at")

	ghost := uuid.New()
	_, err = f.svc.Create(f.ctx, lines.CreateInput{MSISDN: "+989121234567", Type: "physical", OperatorID: &ghost, AssignedUserID: &ghost})
	d = fields(t, err)
	require.Contains(t, d, "operator_id")
	require.Contains(t, d, "assigned_user_id")
}

func TestCreateNormalisesAndEnforcesUniqueness(t *testing.T) {
	f := setup(t)
	op := f.operator(t, "MCI")
	usr := f.user(t, "u@example.com")
	l, err := f.svc.Create(f.ctx, lines.CreateInput{MSISDN: "0098 912-123-4567", ICCID: "89980000000000000001", Type: "physical",
		OperatorID: &op.ID, AssignedUserID: &usr})
	require.NoError(t, err)
	require.Equal(t, "+989121234567", *l.MSISDN)
	require.Equal(t, "inactive", l.Status, "default status")

	_, err = f.svc.Create(f.ctx, lines.CreateInput{MSISDN: "+98 912 123 4567", Type: "physical"})
	require.ErrorIs(t, err, lines.ErrExists)
	_, err = f.svc.Create(f.ctx, lines.CreateInput{MSISDN: "+989121110000", ICCID: "89980000000000000001", Type: "physical"})
	require.ErrorIs(t, err, lines.ErrExists, "ICCID is unique")

	// iccid-only line (number not known yet) is fine
	_, err = f.svc.Create(f.ctx, lines.CreateInput{ICCID: "89980000000000000002", Type: "physical"})
	require.NoError(t, err)
	_, err = f.svc.Create(f.ctx, lines.CreateInput{ICCID: "89980000000000000003", Type: "esim", Provider: "mock", ProviderRef: "r-1"})
	require.NoError(t, err)
	_, err = f.svc.Create(f.ctx, lines.CreateInput{ICCID: "89980000000000000004", Type: "esim", Provider: "mock", ProviderRef: "r-1"})
	require.ErrorIs(t, err, lines.ErrExists, "a provider profile belongs to one line")
	// the failed create left nothing behind
	_, total, _ := f.svc.List(f.ctx, lines.ListFilter{Limit: 50})
	require.EqualValues(t, 3, total)
}

func TestListFilters(t *testing.T) {
	f := setup(t)
	op := f.operator(t, "MCI")
	usr := f.user(t, "u@example.com")
	soon, later := time.Now().Add(5*24*time.Hour), time.Now().Add(90*24*time.Hour)
	a, err := f.svc.Create(f.ctx, lines.CreateInput{MSISDN: "+989121111111", Type: "physical", Status: "active", OperatorID: &op.ID, ExpiresAt: &soon})
	require.NoError(t, err)
	b, err := f.svc.Create(f.ctx, lines.CreateInput{MSISDN: "+989122222222", Type: "physical", Status: "suspended", AssignedUserID: &usr, ExpiresAt: &later})
	require.NoError(t, err)
	c := f.esimLine(t, "+989123333333", "ref-c")

	ids := func(fl lines.ListFilter) []uuid.UUID {
		fl.Limit = 50
		items, _, err := f.svc.List(f.ctx, fl)
		require.NoError(t, err)
		out := []uuid.UUID{}
		for _, i := range items {
			out = append(out, i.ID)
		}
		return out
	}
	require.ElementsMatch(t, []uuid.UUID{a.ID}, ids(lines.ListFilter{Status: "active"}))
	require.ElementsMatch(t, []uuid.UUID{c.ID}, ids(lines.ListFilter{Type: "esim"}))
	require.ElementsMatch(t, []uuid.UUID{a.ID}, ids(lines.ListFilter{OperatorID: &op.ID}))
	require.ElementsMatch(t, []uuid.UUID{b.ID}, ids(lines.ListFilter{AssignedUserID: &usr}))
	require.ElementsMatch(t, []uuid.UUID{b.ID}, ids(lines.ListFilter{Search: "2222"}))
	week, quarter := 7, 120
	require.ElementsMatch(t, []uuid.UUID{a.ID}, ids(lines.ListFilter{ExpiringDays: &week}))
	require.ElementsMatch(t, []uuid.UUID{a.ID, b.ID}, ids(lines.ListFilter{ExpiringDays: &quarter}))

	items, total, _ := f.svc.List(f.ctx, lines.ListFilter{Limit: 1, Offset: 1})
	require.EqualValues(t, 3, total)
	require.Len(t, items, 1)

	got, err := f.svc.Get(f.ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, "MCI", *got.OperatorName)
	require.InDelta(t, 4, *got.DaysToExpiry, 1)
	_, err = f.svc.Get(f.ctx, uuid.New())
	require.ErrorIs(t, err, lines.ErrNotFound)
}

func TestUpdateTriState(t *testing.T) {
	f := setup(t)
	op := f.operator(t, "MCI")
	usr := f.user(t, "u@example.com")
	exp := time.Now().Add(30 * 24 * time.Hour)
	l, _ := f.svc.Create(f.ctx, lines.CreateInput{MSISDN: "+989121111111", Type: "physical", OperatorID: &op.ID, ExpiresAt: &exp})

	var in lines.UpdateInput
	require.NoError(t, json.Unmarshal([]byte(`{"status":"active"}`), &in))
	got, err := f.svc.Update(f.ctx, l.ID, in)
	require.NoError(t, err)
	require.Equal(t, "active", got.Status)
	require.NotNil(t, got.OperatorID, "absent fields stay untouched")
	require.NotNil(t, got.ExpiresAt)

	in = lines.UpdateInput{}
	require.NoError(t, json.Unmarshal([]byte(fmt.Sprintf(`{"operator_id":null,"expires_at":null,"assigned_user_id":"%s"}`, usr)), &in))
	got, err = f.svc.Update(f.ctx, l.ID, in)
	require.NoError(t, err)
	require.Nil(t, got.OperatorID, "explicit null clears the field")
	require.Nil(t, got.ExpiresAt)
	require.Equal(t, usr, *got.AssignedUserID)
	require.Equal(t, "active", got.Status)

	in = lines.UpdateInput{}
	require.NoError(t, json.Unmarshal([]byte(`{"status":"bogus","port":{"device_id":"`+uuid.NewString()+`","port_no":-1}}`), &in))
	d := fields(t, func() error { _, err := f.svc.Update(f.ctx, l.ID, in); return err }())
	require.Contains(t, d, "status")
	require.Contains(t, d, "port")

	in = lines.UpdateInput{}
	require.NoError(t, json.Unmarshal([]byte(fmt.Sprintf(`{"operator_id":"%s"}`, uuid.New())), &in))
	_, err = f.svc.Update(f.ctx, l.ID, in)
	require.Contains(t, fields(t, err), "operator_id")

	in = lines.UpdateInput{}
	require.NoError(t, json.Unmarshal([]byte(`{"activated_at":"2030-01-02T00:00:00Z","expires_at":"2030-01-01T00:00:00Z"}`), &in))
	_, err = f.svc.Update(f.ctx, l.ID, in)
	require.Contains(t, fields(t, err), "expires_at")

	_, err = f.svc.Update(f.ctx, uuid.New(), lines.UpdateInput{})
	require.ErrorIs(t, err, lines.ErrNotFound)

	_, err = json.Marshal(got)
	require.NoError(t, err)
	var bad lines.UpdateInput
	require.Error(t, json.Unmarshal([]byte(`{"operator_id":123}`), &bad))
}

func (f *fx) device(t *testing.T, name string, ports ...int) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := f.pool.Exec(f.ctx, `INSERT INTO devices (id, name, adapter, host, port) VALUES ($1,$2,'mock',$3,80)`, id, name, name+".local")
	require.NoError(t, err)
	for _, p := range ports {
		_, err = f.pool.Exec(f.ctx, `INSERT INTO device_ports (device_id, port_no, status) VALUES ($1,$2,'up')`, id, p)
		require.NoError(t, err)
	}
	return id
}

func port(t *testing.T, dev uuid.UUID, no int) lines.UpdateInput {
	var in lines.UpdateInput
	require.NoError(t, json.Unmarshal([]byte(fmt.Sprintf(`{"port":{"device_id":"%s","port_no":%d}}`, dev, no)), &in))
	return in
}

func TestPortAssignment(t *testing.T) {
	f := setup(t)
	dev := f.device(t, "gw1", 1, 2)
	a, b := f.physical(t, "+989121111111"), f.physical(t, "+989122222222")

	got, err := f.svc.Update(f.ctx, a.ID, port(t, dev, 1))
	require.NoError(t, err)
	require.Equal(t, &lines.PortRef{DeviceID: dev, PortNo: 1}, got.Port)

	_, err = f.svc.Update(f.ctx, b.ID, port(t, dev, 1))
	require.ErrorIs(t, err, lines.ErrPortOccupied)
	_, err = f.svc.Update(f.ctx, b.ID, port(t, dev, 9))
	require.Contains(t, fields(t, err)["port"], "sync the device first")
	_, err = f.svc.Update(f.ctx, b.ID, port(t, uuid.New(), 1))
	require.Contains(t, fields(t, err)["port"], "device does not exist")

	// moving a line frees its previous port; re-assigning the same port is idempotent
	got, err = f.svc.Update(f.ctx, a.ID, port(t, dev, 2))
	require.NoError(t, err)
	require.Equal(t, 2, got.Port.PortNo)
	_, err = f.svc.Update(f.ctx, a.ID, port(t, dev, 2))
	require.NoError(t, err)
	got, err = f.svc.Update(f.ctx, b.ID, port(t, dev, 1))
	require.NoError(t, err, "port 1 was freed")
	require.Equal(t, 1, got.Port.PortNo)

	// a failed assignment must not drop the line's current port (transaction rolled back)
	_, err = f.svc.Update(f.ctx, b.ID, port(t, dev, 2))
	require.ErrorIs(t, err, lines.ErrPortOccupied)
	got, _ = f.svc.Get(f.ctx, b.ID)
	require.Equal(t, 1, got.Port.PortNo)

	var unassign lines.UpdateInput
	require.NoError(t, json.Unmarshal([]byte(`{"port":null}`), &unassign))
	got, err = f.svc.Update(f.ctx, b.ID, unassign)
	require.NoError(t, err)
	require.Nil(t, got.Port)
	devPorts, _ := f.q.ListDevicePorts(f.ctx, dev)
	require.Nil(t, devPorts[0].LineID)

	items, _, _ := f.svc.List(f.ctx, lines.ListFilter{Limit: 10})
	withPort := 0
	for _, i := range items {
		if i.Port != nil {
			withPort++
		}
	}
	require.Equal(t, 1, withPort)
}

func TestEsimSync(t *testing.T) {
	f := setup(t)
	l := f.esimLine(t, "+989121111111", "ref-1")
	prof, err := f.svc.GetProfile(f.ctx, *l.EsimProfileID)
	require.NoError(t, err)
	require.Equal(t, "unknown", prof.State)
	require.Nil(t, prof.SyncedAt)

	limit := int64(5_000_000_000)
	exp := time.Now().Add(20 * 24 * time.Hour).Truncate(time.Second)
	f.mock.Set("ref-1", lines.ProfileInfo{ICCID: *l.ICCID, State: lines.StateActive, ExpiresAt: &exp, Usage: &lines.Usage{UsedBytes: 1234, LimitBytes: &limit}})

	res, err := f.svc.SyncProfile(f.ctx, prof.ID)
	require.NoError(t, err)
	require.Equal(t, "active", res.State)
	require.Equal(t, "active", res.LineStatus)

	prof, _ = f.svc.GetProfile(f.ctx, prof.ID)
	require.Equal(t, "active", prof.State)
	require.NotNil(t, prof.SyncedAt)
	require.JSONEq(t, `{"used_bytes":1234,"limit_bytes":5000000000}`, string(prof.Usage))
	require.Equal(t, *l.MSISDN, *prof.LineMSISDN)
	line, _ := f.svc.Get(f.ctx, l.ID)
	require.Equal(t, "active", line.Status)
	require.WithinDuration(t, exp, *line.ExpiresAt, time.Second)

	// provider reports suspended; a terminated line is never resurrected
	f.mock.Set("ref-1", lines.ProfileInfo{State: lines.StateSuspended})
	_, err = f.svc.SyncProfile(f.ctx, prof.ID)
	require.NoError(t, err)
	line, _ = f.svc.Get(f.ctx, l.ID)
	require.Equal(t, "suspended", line.Status)
	require.WithinDuration(t, exp, *line.ExpiresAt, time.Second, "no expiry reported => keep ours")
	term := "terminated"
	_, _ = f.svc.Update(f.ctx, l.ID, lines.UpdateInput{Status: &term})
	f.mock.Set("ref-1", lines.ProfileInfo{State: lines.StateActive})
	res, _ = f.svc.SyncProfile(f.ctx, prof.ID)
	require.Equal(t, "terminated", res.LineStatus)

	// unknown provider states are stored as unknown
	f.mock.Set("ref-1", lines.ProfileInfo{State: "weird-vendor-state"})
	res, _ = f.svc.SyncProfile(f.ctx, prof.ID)
	require.Equal(t, "unknown", res.State)

	_, err = f.svc.SyncProfile(f.ctx, uuid.New())
	require.ErrorIs(t, err, lines.ErrProfileMissing)
	_, err = f.svc.GetProfile(f.ctx, uuid.New())
	require.ErrorIs(t, err, lines.ErrProfileMissing)
}

func TestEsimSyncFailures(t *testing.T) {
	f := setup(t)
	l := f.esimLine(t, "+989121111111", "ref-x")
	pid := *l.EsimProfileID
	cases := []struct {
		name   string
		setup  func()
		reason string
	}{
		{"not found", func() {}, "not_found"},
		{"unavailable", func() { f.mock.SetError("ref-x", fmt.Errorf("503: %w", lines.ErrProviderUnavailable)) }, "unavailable"},
		{"timeout", func() { f.mock.SetError("ref-x", context.DeadlineExceeded) }, "unavailable"},
		{"auth", func() { f.mock.SetError("ref-x", lines.ErrProviderAuth) }, "auth"},
		{"other", func() { f.mock.SetError("ref-x", fmt.Errorf("boom")) }, "error"},
		{"iccid mismatch", func() {
			f.mock.SetError("ref-x", nil)
			f.mock.Set("ref-x", lines.ProfileInfo{ICCID: "89990000000000000000", State: lines.StateActive})
		}, "iccid_mismatch"},
	}
	for _, c := range cases {
		c.setup()
		_, err := f.svc.SyncProfile(f.ctx, pid)
		var se *lines.SyncError
		require.ErrorAs(t, err, &se, c.name)
		require.Equal(t, c.reason, se.Reason, c.name)
		p, _ := f.svc.GetProfile(f.ctx, pid)
		require.NotEmpty(t, p.LastError, c.name)
	}
	line, _ := f.svc.Get(f.ctx, l.ID)
	require.Equal(t, "inactive", line.Status, "failed syncs never change the line")

	f.mock.Set("ref-x", lines.ProfileInfo{ICCID: *l.ICCID, State: lines.StateActive})
	_, err := f.svc.SyncProfile(f.ctx, pid)
	require.NoError(t, err)
	p, _ := f.svc.GetProfile(f.ctx, pid)
	require.Empty(t, p.LastError, "success clears the error")
}

func TestSyncOperations(t *testing.T) {
	f := setup(t)
	l := f.esimLine(t, "+989121111111", "ref-op")
	f.mock.Set("ref-op", lines.ProfileInfo{State: lines.StateActive})

	op, replayed, err := f.svc.SyncLineOperation(f.ctx, l.ID, "k1")
	require.NoError(t, err)
	require.False(t, replayed)
	require.Equal(t, "succeeded", op.Status)
	require.Equal(t, "esim.sync", op.Kind)
	op2, replayed, err := f.svc.SyncOperation(f.ctx, *l.EsimProfileID, "k1")
	require.NoError(t, err)
	require.True(t, replayed)
	require.Equal(t, op.ID, op2.ID)
	require.Equal(t, 1, f.mock.Calls("ref-op"), "replay does not call the provider")

	other := f.esimLine(t, "+989122222222", "ref-op2")
	_, _, err = f.svc.SyncLineOperation(f.ctx, other.ID, "k1")
	require.ErrorIs(t, err, operations.ErrKeyReused)

	f.mock.SetError("ref-op", lines.ErrProviderUnavailable)
	op, _, err = f.svc.SyncLineOperation(f.ctx, l.ID, "")
	require.NoError(t, err, "provider failure is reported inside the operation")
	require.Equal(t, "failed", op.Status)
	require.Contains(t, op.Error.String, "unavailable")

	phys := f.physical(t, "+989123333333")
	_, _, err = f.svc.SyncLineOperation(f.ctx, phys.ID, "")
	require.ErrorIs(t, err, lines.ErrNotESim)
	_, _, err = f.svc.SyncLineOperation(f.ctx, uuid.New(), "")
	require.ErrorIs(t, err, lines.ErrNotFound)
	_, _, err = f.svc.SyncOperation(f.ctx, uuid.New(), "")
	require.ErrorIs(t, err, lines.ErrProfileMissing)

	logs, _ := f.q.ListAuditLogs(f.ctx, dbgen.ListAuditLogsParams{Limit: 50})
	found := false
	for _, a := range logs {
		found = found || a.Action == "esim.sync"
	}
	require.True(t, found)
}

func TestListProfilesAndSyncAll(t *testing.T) {
	f := setup(t)
	var ids []uuid.UUID
	for i := 0; i < 6; i++ {
		ref := fmt.Sprintf("bulk-%d", i)
		l := f.esimLine(t, fmt.Sprintf("+98912000000%d", i), ref)
		ids = append(ids, *l.EsimProfileID)
		if i != 5 { // one profile is unknown to the provider
			f.mock.Set(ref, lines.ProfileInfo{State: lines.StateActive})
		}
	}
	f.svc.SyncAll(f.ctx, 3)
	items, total, err := f.svc.ListProfiles(f.ctx, lines.ProfileFilter{State: "active", Limit: 50})
	require.NoError(t, err)
	require.EqualValues(t, 5, total)
	require.Len(t, items, 5)
	_, total, _ = f.svc.ListProfiles(f.ctx, lines.ProfileFilter{Provider: "other", Limit: 10})
	require.EqualValues(t, 0, total)
	bad, _ := f.svc.GetProfile(f.ctx, ids[5])
	require.NotEmpty(t, bad.LastError, "one failing profile does not stop the others")

	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan struct{})
	go func() { f.svc.RunSync(ctx, 20*time.Millisecond); close(done) }()
	require.Eventually(t, func() bool { return f.mock.Calls("bulk-0") >= 4 }, 3*time.Second, 10*time.Millisecond)
	cancel()
	<-done
	f.svc.RunSync(f.ctx, 0) // disabled: returns immediately
	f.svc.RunMaintenance(f.ctx, 0)
}

func TestExpiryWarningsAndExpiration(t *testing.T) {
	f := setup(t)
	mk := func(msisdn, status string, in time.Duration) lines.Line {
		exp := time.Now().Add(in)
		l, err := f.svc.Create(f.ctx, lines.CreateInput{MSISDN: msisdn, Type: "physical", Status: status, ExpiresAt: &exp})
		require.NoError(t, err)
		return l
	}
	soon := mk("+989121111111", "active", 3*24*time.Hour)
	mk("+989122222222", "active", 60*24*time.Hour)
	mk("+989123333333", "suspended", 2*24*time.Hour) // not active: no warning
	gone := mk("+989124444444", "active", -time.Hour)

	warned, expired, err := f.svc.CheckExpiry(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, warned)
	require.Equal(t, 1, expired)
	g, _ := f.svc.Get(f.ctx, gone.ID)
	require.Equal(t, "expired", g.Status)
	require.Negative(t, *g.DaysToExpiry)

	warned, expired, err = f.svc.CheckExpiry(f.ctx)
	require.NoError(t, err)
	require.Zero(t, warned+expired, "each warning is recorded only once")

	// extending the expiry and then letting it approach again re-arms the warning
	var in lines.UpdateInput
	require.NoError(t, json.Unmarshal([]byte(fmt.Sprintf(`{"expires_at":"%s"}`, time.Now().Add(2*24*time.Hour).Format(time.RFC3339))), &in))
	_, err = f.svc.Update(f.ctx, soon.ID, in)
	require.NoError(t, err)
	warned, _, _ = f.svc.CheckExpiry(f.ctx)
	require.Equal(t, 1, warned)

	logs, _ := f.q.ListAuditLogs(f.ctx, dbgen.ListAuditLogsParams{Limit: 100})
	counts := map[string]int{}
	for _, a := range logs {
		counts[a.Action]++
		if a.Action == "line.expiry_warning" || a.Action == "line.expired" {
			require.Equal(t, "system", a.ActorType)
		}
	}
	require.Equal(t, 2, counts["line.expiry_warning"])
	require.Equal(t, 1, counts["line.expired"])
}
