package devices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/operations"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
)

// Event types.
const (
	EventOnline       = "device.online"
	EventOffline      = "device.offline"
	EventSyncFailed   = "device.sync_failed"
	EventAuthFailed   = "device.auth_failed"
	EventPortChanged  = "port.status_changed"
	statusOnline      = "online"
	statusOffline     = "offline"
	failureReasonConn = "unreachable"
	failureReasonAuth = "auth"
)

// SyncResult summarises one successful sync.
type SyncResult struct {
	Status         string `json:"status"`
	Ports          int    `json:"ports"`
	ChangedPorts   int    `json:"changed_ports"`
	Firmware       string `json:"firmware"`
	WentBackOnline bool   `json:"went_back_online"`
}

// SyncError is returned by a failed sync; Reason is "unreachable", "auth" or "error".
type SyncError struct {
	Reason string
	Err    error
}

func (e *SyncError) Error() string { return "device sync failed (" + e.Reason + "): " + e.Err.Error() }
func (e *SyncError) Unwrap() error { return e.Err }

func eventPayload(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func (s *Service) event(ctx context.Context, q *dbgen.Queries, id uuid.UUID, port *int32, typ, sev string, payload any) {
	if err := q.InsertDeviceEvent(ctx, dbgen.InsertDeviceEventParams{DeviceID: id, PortNo: pgInt(port), Type: typ, Severity: sev, Payload: eventPayload(payload)}); err != nil {
		s.log.ErrorContext(ctx, "insert device event", "error", err, "device_id", id)
	}
}

// SyncDevice contacts the device through its adapter and stores the result.
// Syncs of the same device are serialised. Connectivity rules:
//   - a failed sync increments consecutive_failures; at OfflineThreshold the device becomes
//     offline (device.offline event, ports set to offline);
//   - the first failure of a streak records one device.sync_failed event (no flood while down);
//   - rejected credentials never mark a device offline; they record device.auth_failed once per streak;
//   - a successful sync resets the counter, and a return from offline records device.online.
func (s *Service) SyncDevice(ctx context.Context, id uuid.UUID) (SyncResult, error) {
	mu := s.lock(id)
	mu.Lock()
	defer mu.Unlock()

	dev, err := s.q.GetDevice(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return SyncResult{}, ErrNotFound
	}
	if err != nil {
		return SyncResult{}, err
	}
	ad, ok := s.reg[dev.Adapter]
	if !ok {
		return SyncResult{}, fmt.Errorf("adapter %q is not available", dev.Adapter)
	}
	cr, err := s.open(dev)
	if err != nil {
		return SyncResult{}, err
	}
	conn := Connection{Host: dev.Host, Port: int(dev.Port), Username: cr.Username, Password: cr.Password}

	cctx, cancel := context.WithTimeout(ctx, s.opt.CallTimeout)
	defer cancel()
	st, err := ad.GetStatus(cctx, conn)
	var ports []PortStatus
	if err == nil {
		ports, err = ad.GetPorts(cctx, conn)
	}
	if err != nil {
		return SyncResult{}, s.recordFailure(context.WithoutCancel(ctx), dev, err)
	}
	return s.recordSuccess(ctx, dev, st, ports)
}

func (s *Service) recordFailure(ctx context.Context, dev dbgen.Device, cause error) error {
	reason := "error"
	switch {
	case errors.Is(cause, ErrAuth):
		reason = failureReasonAuth
	case errors.Is(cause, ErrUnreachable), errors.Is(cause, context.DeadlineExceeded):
		reason = failureReasonConn
	}
	failures := dev.ConsecutiveFailures + 1
	status := dev.Status
	becameOffline := false
	if reason != failureReasonAuth && int(failures) >= s.opt.OfflineThreshold && status != statusOffline {
		status, becameOffline = statusOffline, true
	}
	msg := cause.Error()
	if len(msg) > 300 {
		msg = msg[:300]
	}
	err := s.withTx(ctx, func(q *dbgen.Queries) error {
		if _, err := q.SetDeviceHealth(ctx, dbgen.SetDeviceHealthParams{ID: dev.ID, Status: status, LastError: msg, ConsecutiveFailures: failures}); err != nil {
			return err
		}
		if failures == 1 { // once per streak
			typ, sev := EventSyncFailed, "warning"
			if reason == failureReasonAuth {
				typ, sev = EventAuthFailed, "error"
			}
			s.event(ctx, q, dev.ID, nil, typ, sev, map[string]any{"reason": reason})
		}
		if becameOffline {
			s.event(ctx, q, dev.ID, nil, EventOffline, "error", map[string]any{"after_failures": failures, "reason": reason})
			return q.SetAllPortsStatus(ctx, dbgen.SetAllPortsStatusParams{DeviceID: dev.ID, Status: PortOffline})
		}
		return nil
	})
	if err != nil {
		return err
	}
	return &SyncError{Reason: reason, Err: cause}
}

func (s *Service) recordSuccess(ctx context.Context, dev dbgen.Device, st DeviceStatus, ports []PortStatus) (SyncResult, error) {
	res := SyncResult{Status: statusOnline, Ports: len(ports), Firmware: st.Firmware}
	err := s.withTx(ctx, func(q *dbgen.Queries) error {
		old, err := q.ListDevicePorts(ctx, dev.ID)
		if err != nil {
			return err
		}
		prev := make(map[int32]string, len(old))
		for _, p := range old {
			prev[p.PortNo] = p.Status
		}
		nos := make([]int32, 0, len(ports))
		for _, p := range ports {
			state := p.State
			if state == "" || state == PortOffline {
				state = PortUnknown
			}
			var sig *int32
			if p.Signal != nil {
				v := int32(max(0, min(100, *p.Signal)))
				sig = &v
			}
			if err := q.UpsertDevicePort(ctx, dbgen.UpsertDevicePortParams{DeviceID: dev.ID, PortNo: int32(p.No), Status: state, Signal: pgInt(sig)}); err != nil {
				return err
			}
			nos = append(nos, int32(p.No))
			if before, seen := prev[int32(p.No)]; seen && before != state && before != PortOffline {
				res.ChangedPorts++
				sev := "info"
				if state == PortDown || state == PortError {
					sev = "warning"
				}
				no := int32(p.No)
				s.event(ctx, q, dev.ID, &no, EventPortChanged, sev, map[string]string{"from": before, "to": state})
			}
		}
		if err := q.DeleteStalePorts(ctx, dbgen.DeleteStalePortsParams{DeviceID: dev.ID, Column2: nos}); err != nil {
			return err
		}
		if _, err := q.SetDeviceHealth(ctx, dbgen.SetDeviceHealthParams{ID: dev.ID, Status: statusOnline, LastError: "", ConsecutiveFailures: 0,
			Firmware: pgtype.Text{String: st.Firmware, Valid: st.Firmware != ""}, LastSeenAt: ptr(time.Now())}); err != nil {
			return err
		}
		if dev.Status == statusOffline {
			res.WentBackOnline = true
			s.event(ctx, q, dev.ID, nil, EventOnline, "info", map[string]any{"after_failures": dev.ConsecutiveFailures})
		}
		return nil
	})
	return res, err
}

func ptr[T any](v T) *T { return &v }

// SyncOperation is the manual sync entry point (POST /devices/{id}/sync): it runs SyncDevice as
// an idempotent operation recorded in the operations table and audited.
func (s *Service) SyncOperation(ctx context.Context, id uuid.UUID, idemKey string) (dbgen.Operation, bool, error) {
	if _, err := s.q.GetDevice(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return dbgen.Operation{}, false, ErrNotFound
	} else if err != nil {
		return dbgen.Operation{}, false, err
	}
	op, replayed, err := s.ops.Run(ctx, "device.sync", id.String(), idemKey, func(ctx context.Context) (any, error) {
		r, err := s.SyncDevice(ctx, id)
		if err != nil {
			return nil, err
		}
		return r, nil
	})
	if replayed || errors.Is(err, operations.ErrKeyReused) || errors.Is(err, operations.ErrInProgress) {
		return op, replayed, err
	}
	var se *SyncError
	if err != nil && !errors.As(err, &se) {
		return op, false, err // infrastructure error, not a device failure
	}
	_ = s.audit.Record(ctx, audit.Entry{Action: "device.sync", Entity: "device", EntityID: id.String(),
		After: map[string]string{"operation_id": op.ID.String(), "status": op.Status}})
	return op, false, nil // a failed sync is reported inside the operation
}

// ---- background poller ------------------------------------------------------

// Poll syncs every device once, at most `concurrency` at a time.
func (s *Service) Poll(ctx context.Context, concurrency int) {
	devs, err := s.q.ListAllDevices(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "poller: list devices", "error", err)
		return
	}
	sem := make(chan struct{}, max(1, concurrency))
	var wg sync.WaitGroup
	for _, d := range devs {
		sem <- struct{}{}
		wg.Add(1)
		go func(id uuid.UUID) {
			defer func() { <-sem; wg.Done() }()
			if _, err := s.SyncDevice(ctx, id); err != nil {
				var se *SyncError
				if !errors.As(err, &se) && !errors.Is(err, context.Canceled) {
					s.log.ErrorContext(ctx, "poller: sync", "error", err, "device_id", id)
				}
			}
		}(d.ID)
	}
	wg.Wait()
}

// RunPoller polls every interval until ctx is cancelled. interval <= 0 disables it.
func (s *Service) RunPoller(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	s.Poll(ctx, 5)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Poll(ctx, 5)
		}
	}
}
