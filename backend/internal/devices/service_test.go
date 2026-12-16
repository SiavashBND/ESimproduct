package devices_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/devices"
	"github.com/siavashbnd/esimproduct/backend/internal/devices/adapter/goip"
	"github.com/siavashbnd/esimproduct/backend/internal/operations"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/crypto"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/testutil"
)

type fx struct {
	svc    *devices.Service
	mock   *goip.Mock
	q      *dbgen.Queries
	cipher *crypto.Cipher
	ctx    context.Context
}

func setup(t *testing.T) *fx {
	t.Helper()
	pool := testutil.NewDB(t)
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	c, err := crypto.New(key)
	require.NoError(t, err)
	mock := goip.NewMock()
	svc := devices.NewService(pool, c, devices.Registry{"mock": mock}, audit.NewRecorder(pool), operations.NewStore(pool),
		devices.Options{OfflineThreshold: 3, CallTimeout: 2 * time.Second}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := httpx.WithMeta(context.Background(), &httpx.Meta{RequestID: "t", ActorType: "anonymous"})
	return &fx{svc: svc, mock: mock, q: dbgen.New(pool), cipher: c, ctx: ctx}
}

func (f *fx) mk(t *testing.T, name, host string) devices.Device {
	t.Helper()
	d, err := f.svc.Create(f.ctx, devices.CreateInput{Name: name, Model: "GoIP-4", Serial: "S-" + name, Adapter: "mock",
		Host: host, Port: 80, Username: "admin", Password: goip.MockPassword}, true)
	require.NoError(t, err)
	return d
}

func (f *fx) events(t *testing.T, id uuid.UUID) []string {
	t.Helper()
	ev, _, err := f.svc.ListEvents(f.ctx, id, devices.EventFilter{Limit: 100})
	require.NoError(t, err)
	out := make([]string, len(ev))
	for i := range ev { // oldest first
		out[len(ev)-1-i] = ev[i].Type
	}
	return out
}

func fields(t *testing.T, err error) map[string]string {
	t.Helper()
	var he *httpx.Error
	require.ErrorAs(t, err, &he)
	require.Equal(t, "VALIDATION_ERROR", he.Code)
	return he.Details
}

func TestCreateValidationAndUniqueness(t *testing.T) {
	f := setup(t)
	_, err := f.svc.Create(f.ctx, devices.CreateInput{Name: " ", Adapter: "goip", Host: "http://x:80", Port: 0, Model: string(make([]byte, 101))}, true)
	d := fields(t, err)
	for _, k := range []string{"name", "adapter", "host", "port", "model"} {
		require.Contains(t, d, k)
	}
	require.Contains(t, d["adapter"], "mock")

	a := f.mk(t, "Office", "10.0.0.5")
	require.Equal(t, "10.0.0.5", *a.Host)
	require.Equal(t, "unknown", a.Status)

	_, err = f.svc.Create(f.ctx, devices.CreateInput{Name: "office", Adapter: "mock", Host: "10.0.0.6", Port: 80}, true)
	require.ErrorIs(t, err, devices.ErrExists, "name is case-insensitive unique")
	_, err = f.svc.Create(f.ctx, devices.CreateInput{Name: "Other", Adapter: "mock", Host: "10.0.0.5", Port: 80}, true)
	require.ErrorIs(t, err, devices.ErrExists, "host:port is unique")
	_, err = f.svc.Create(f.ctx, devices.CreateInput{Name: "Other", Adapter: "mock", Host: "10.0.0.5", Port: 81}, true)
	require.NoError(t, err, "same host, different port is fine")
}

func TestCredentialsAreEncryptedAndBoundToDevice(t *testing.T) {
	f := setup(t)
	d := f.mk(t, "Secure", "10.0.0.9")
	row, err := f.q.GetDevice(f.ctx, d.ID)
	require.NoError(t, err)
	require.NotEmpty(t, row.CredentialsEncrypted)
	require.NotContains(t, string(row.CredentialsEncrypted), goip.MockPassword)
	require.NotContains(t, string(row.CredentialsEncrypted), "admin")

	pt, err := f.cipher.Decrypt(row.CredentialsEncrypted, []byte("device:"+d.ID.String()))
	require.NoError(t, err)
	require.Contains(t, string(pt), goip.MockPassword)
	_, err = f.cipher.Decrypt(row.CredentialsEncrypted, []byte("device:"+uuid.NewString()))
	require.Error(t, err, "ciphertext copied to another device row must not decrypt")

	// credentials never leak through the API model or the audit log
	b, _ := json.Marshal(d)
	require.NotContains(t, string(b), goip.MockPassword)
	logs, _ := f.q.ListAuditLogs(f.ctx, dbgen.ListAuditLogsParams{Limit: 50})
	for _, l := range logs {
		require.NotContains(t, string(l.After), goip.MockPassword)
	}
}

func TestAddressHiddenWithoutPermission(t *testing.T) {
	f := setup(t)
	d := f.mk(t, "Hidden", "10.1.1.1")
	got, err := f.svc.Get(f.ctx, d.ID, false)
	require.NoError(t, err)
	require.Nil(t, got.Host)
	require.Nil(t, got.Port)
	b, _ := json.Marshal(got)
	require.NotContains(t, string(b), "10.1.1.1")
	list, _, _ := f.svc.List(f.ctx, devices.ListFilter{Limit: 10}, false)
	b, _ = json.Marshal(list)
	require.NotContains(t, string(b), "10.1.1.1")
}

func TestSyncStoresStatusAndPorts(t *testing.T) {
	f := setup(t)
	d := f.mk(t, "A", "10.0.0.1")
	res, err := f.svc.SyncDevice(f.ctx, d.ID)
	require.NoError(t, err)
	require.Equal(t, "online", res.Status)
	require.Equal(t, 4, res.Ports)

	st, err := f.svc.GetStatus(f.ctx, d.ID, true)
	require.NoError(t, err)
	require.Equal(t, "online", st.Device.Status)
	require.Equal(t, "mock-1.0", st.Device.Firmware)
	require.NotNil(t, st.Device.LastSeenAt)
	require.Equal(t, devices.PortSummary{"total": 4, "up": 2, "no_sim": 1, "down": 1}, st.Ports)

	ports, _ := f.svc.ListPorts(f.ctx, d.ID)
	require.Equal(t, int32(1), ports[0].PortNo)
	require.EqualValues(t, 80, *ports[0].Signal)
	require.Nil(t, ports[2].Signal)
	require.Empty(t, f.events(t, d.ID), "first sync produces no events")

	_, err = f.svc.SyncDevice(f.ctx, uuid.New())
	require.ErrorIs(t, err, devices.ErrNotFound)
}

func TestPortChangesAndStalePorts(t *testing.T) {
	f := setup(t)
	d := f.mk(t, "A", "10.0.0.2")
	s := func(v int) *int { return &v }
	f.mock.SetPorts("10.0.0.2", []devices.PortStatus{{No: 1, State: devices.PortUp, Signal: s(70)}, {No: 2, State: devices.PortUp}, {No: 3, State: devices.PortNoSIM}})
	_, err := f.svc.SyncDevice(f.ctx, d.ID)
	require.NoError(t, err)

	f.mock.SetPorts("10.0.0.2", []devices.PortStatus{{No: 1, State: devices.PortDown}, {No: 2, State: devices.PortUp, Signal: s(500)}})
	res, err := f.svc.SyncDevice(f.ctx, d.ID)
	require.NoError(t, err)
	require.Equal(t, 1, res.ChangedPorts)

	ports, _ := f.svc.ListPorts(f.ctx, d.ID)
	require.Len(t, ports, 2, "port 3 disappeared and is removed")
	require.EqualValues(t, 100, *ports[1].Signal, "signal is clamped to 0..100")

	ev, _, _ := f.svc.ListEvents(f.ctx, d.ID, devices.EventFilter{Severity: "warning", Limit: 10})
	require.Len(t, ev, 1)
	require.Equal(t, devices.EventPortChanged, ev[0].Type)
	require.EqualValues(t, 1, *ev[0].PortNo)
	require.JSONEq(t, `{"from":"up","to":"down"}`, string(ev[0].Payload))
}

func TestOfflineDetectionAndRecovery(t *testing.T) {
	f := setup(t)
	d := f.mk(t, "A", "10.0.0.3")
	_, err := f.svc.SyncDevice(f.ctx, d.ID)
	require.NoError(t, err)

	f.mock.SetError("10.0.0.3", fmt.Errorf("tcp: %w", devices.ErrUnreachable))
	status := func() devices.Device { s, _ := f.svc.GetStatus(f.ctx, d.ID, true); return s.Device }

	for i := 1; i <= 2; i++ {
		_, err = f.svc.SyncDevice(f.ctx, d.ID)
		var se *devices.SyncError
		require.ErrorAs(t, err, &se)
		require.Equal(t, "unreachable", se.Reason)
		require.Equal(t, "online", status().Status, "below threshold the device is still considered online (failure %d)", i)
	}
	require.NotEmpty(t, status().LastError)
	require.Equal(t, []string{devices.EventSyncFailed}, f.events(t, d.ID), "one event per failure streak")

	_, err = f.svc.SyncDevice(f.ctx, d.ID) // 3rd failure => offline
	require.Error(t, err)
	require.Equal(t, "offline", status().Status)
	require.Equal(t, []string{devices.EventSyncFailed, devices.EventOffline}, f.events(t, d.ID))
	ports, _ := f.svc.ListPorts(f.ctx, d.ID)
	for _, p := range ports {
		require.Equal(t, devices.PortOffline, p.Status)
	}

	for i := 0; i < 5; i++ { // no event flood while down
		_, _ = f.svc.SyncDevice(f.ctx, d.ID)
	}
	require.Len(t, f.events(t, d.ID), 2)

	f.mock.SetError("10.0.0.3", nil)
	res, err := f.svc.SyncDevice(f.ctx, d.ID)
	require.NoError(t, err)
	require.True(t, res.WentBackOnline)
	require.Equal(t, "online", status().Status)
	require.Empty(t, status().LastError)
	require.Equal(t, []string{devices.EventSyncFailed, devices.EventOffline, devices.EventOnline}, f.events(t, d.ID))
	ports, _ = f.svc.ListPorts(f.ctx, d.ID)
	require.Equal(t, devices.PortUp, ports[0].Status)

	// recovery from offline must not be reported as a port change
	for _, e := range f.events(t, d.ID) {
		require.NotEqual(t, devices.EventPortChanged, e)
	}
	// and a new streak starts a fresh event again
	f.mock.SetError("10.0.0.3", devices.ErrUnreachable)
	_, _ = f.svc.SyncDevice(f.ctx, d.ID)
	require.Len(t, f.events(t, d.ID), 4)
}

func TestWrongCredentialsNeverMarkOffline(t *testing.T) {
	f := setup(t)
	d := f.mk(t, "A", "10.0.0.4")
	_, err := f.svc.SyncDevice(f.ctx, d.ID)
	require.NoError(t, err)
	pw := "wrong"
	_, err = f.svc.Update(f.ctx, d.ID, devices.UpdateInput{Password: &pw}, true)
	require.NoError(t, err)

	for i := 0; i < 5; i++ {
		_, err = f.svc.SyncDevice(f.ctx, d.ID)
		var se *devices.SyncError
		require.ErrorAs(t, err, &se)
		require.Equal(t, "auth", se.Reason)
	}
	st, _ := f.svc.GetStatus(f.ctx, d.ID, true)
	require.Equal(t, "online", st.Device.Status)
	require.Equal(t, []string{devices.EventAuthFailed}, f.events(t, d.ID))

	pw = goip.MockPassword
	_, err = f.svc.Update(f.ctx, d.ID, devices.UpdateInput{Password: &pw}, true)
	require.NoError(t, err)
	_, err = f.svc.SyncDevice(f.ctx, d.ID)
	require.NoError(t, err, "update re-encrypts credentials with the stored username")
}

func TestUpdateAndDelete(t *testing.T) {
	f := setup(t)
	a := f.mk(t, "A", "10.0.1.1")
	b := f.mk(t, "B", "10.0.1.2")

	name, host, port := "Renamed", "10.0.1.9", 8080
	u, err := f.svc.Update(f.ctx, a.ID, devices.UpdateInput{Name: &name, Host: &host, Port: &port}, true)
	require.NoError(t, err)
	require.Equal(t, "Renamed", u.Name)
	require.Equal(t, "10.0.1.9", *u.Host)
	require.Equal(t, 8080, *u.Port)

	dup := "renamed"
	_, err = f.svc.Update(f.ctx, b.ID, devices.UpdateInput{Name: &dup}, true)
	require.ErrorIs(t, err, devices.ErrExists)
	bad := "bad host!"
	_, err = f.svc.Update(f.ctx, b.ID, devices.UpdateInput{Host: &bad}, true)
	require.Contains(t, fields(t, err), "host")
	_, err = f.svc.Update(f.ctx, uuid.New(), devices.UpdateInput{Name: &name}, true)
	require.ErrorIs(t, err, devices.ErrNotFound)

	_, err = f.svc.SyncDevice(f.ctx, b.ID)
	require.NoError(t, err)
	require.NoError(t, f.svc.Delete(f.ctx, b.ID))
	_, err = f.svc.Get(f.ctx, b.ID, true)
	require.ErrorIs(t, err, devices.ErrNotFound)
	require.ErrorIs(t, f.svc.Delete(f.ctx, b.ID), devices.ErrNotFound)
	_, err = f.svc.ListPorts(f.ctx, b.ID)
	require.ErrorIs(t, err, devices.ErrNotFound)
	_, _, err = f.svc.ListEvents(f.ctx, b.ID, devices.EventFilter{Limit: 5})
	require.ErrorIs(t, err, devices.ErrNotFound)

	list, total, err := f.svc.List(f.ctx, devices.ListFilter{Search: "renam", Limit: 10}, true)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, a.ID, list[0].ID)
}

func TestSyncOperationIdempotency(t *testing.T) {
	f := setup(t)
	d := f.mk(t, "A", "10.0.2.1")
	other := f.mk(t, "B", "10.0.2.2")

	op, replayed, err := f.svc.SyncOperation(f.ctx, d.ID, "key-1")
	require.NoError(t, err)
	require.False(t, replayed)
	require.Equal(t, "succeeded", op.Status)
	require.Equal(t, 1, f.mock.Calls("10.0.2.1")/2, "one sync = GetStatus + GetPorts")
	require.JSONEq(t, `{"status":"online","ports":4,"changed_ports":0,"firmware":"mock-1.0","went_back_online":false}`, string(op.Result))

	op2, replayed, err := f.svc.SyncOperation(f.ctx, d.ID, "key-1")
	require.NoError(t, err)
	require.True(t, replayed)
	require.Equal(t, op.ID, op2.ID)
	require.Equal(t, 2, f.mock.Calls("10.0.2.1"), "the device was not contacted again")

	_, _, err = f.svc.SyncOperation(f.ctx, other.ID, "key-1")
	require.ErrorIs(t, err, operations.ErrKeyReused)

	// without a key every call runs
	_, _, _ = f.svc.SyncOperation(f.ctx, d.ID, "")
	_, _, _ = f.svc.SyncOperation(f.ctx, d.ID, "")
	require.Equal(t, 6, f.mock.Calls("10.0.2.1"))

	_, _, err = f.svc.SyncOperation(f.ctx, uuid.New(), "k")
	require.ErrorIs(t, err, devices.ErrNotFound)
}

func TestSyncOperationRecordsFailure(t *testing.T) {
	f := setup(t)
	d := f.mk(t, "down-1", "gw-down.local") // mock: hosts containing "down" are unreachable
	op, _, err := f.svc.SyncOperation(f.ctx, d.ID, "k-fail")
	require.NoError(t, err, "a device failure is reported inside the operation")
	require.Equal(t, "failed", op.Status)
	require.True(t, op.Error.Valid)
	require.Contains(t, op.Error.String, "unreachable")
	require.NotNil(t, op.FinishedAt)
	require.EqualValues(t, 1, op.Attempts)

	logs, _ := f.q.ListAuditLogs(f.ctx, dbgen.ListAuditLogsParams{Limit: 20})
	found := false
	for _, l := range logs {
		found = found || l.Action == "device.sync"
	}
	require.True(t, found)
}

func TestPollSyncsAllDevices(t *testing.T) {
	f := setup(t)
	var ids []uuid.UUID
	for i := 0; i < 7; i++ {
		ids = append(ids, f.mk(t, fmt.Sprintf("D%d", i), fmt.Sprintf("10.0.3.%d", i+1)).ID)
	}
	bad := f.mk(t, "bad", "x-down.local")
	f.svc.Poll(f.ctx, 3)
	for _, id := range ids {
		st, _ := f.svc.GetStatus(f.ctx, id, true)
		require.Equal(t, "online", st.Device.Status)
	}
	st, _ := f.svc.GetStatus(f.ctx, bad.ID, true)
	require.NotEmpty(t, st.Device.LastError, "one failing device does not stop the others")
}

func TestRunPoller(t *testing.T) {
	f := setup(t)
	d := f.mk(t, "A", "10.0.4.1")
	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan struct{})
	go func() { f.svc.RunPoller(ctx, 20*time.Millisecond); close(done) }()
	require.Eventually(t, func() bool { return f.mock.Calls("10.0.4.1") >= 4 }, 3*time.Second, 10*time.Millisecond, "polled repeatedly")
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("poller did not stop")
	}
	_ = d
	// disabled poller returns immediately
	f.svc.RunPoller(f.ctx, 0)
}

func TestCallTimeoutCountsAsUnreachable(t *testing.T) {
	f := setup(t)
	d := f.mk(t, "slow", "10.0.5.1")
	f.mock.SetError("10.0.5.1", context.DeadlineExceeded)
	_, err := f.svc.SyncDevice(f.ctx, d.ID)
	var se *devices.SyncError
	require.ErrorAs(t, err, &se)
	require.Equal(t, "unreachable", se.Reason)
}
