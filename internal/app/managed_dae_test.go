package app

import (
	"context"
	"errors"
	"testing"

	"github.com/tuoro/kdae-panel/internal/dae"
	"github.com/tuoro/kdae-panel/internal/host"
)

type recordingManagedDaeClient struct {
	reloadCalls    int
	reloadPIDCalls []int
}

func (c *recordingManagedDaeClient) Inspect(context.Context) dae.Report { return dae.Report{} }

func (c *recordingManagedDaeClient) Outline(context.Context) (dae.Outline, error) {
	return dae.Outline{}, nil
}

func (c *recordingManagedDaeClient) Validate(context.Context, string) error { return nil }

func (c *recordingManagedDaeClient) Reload(context.Context) error {
	c.reloadCalls++
	return nil
}

func (c *recordingManagedDaeClient) ReloadPID(_ context.Context, pid int) error {
	c.reloadPIDCalls = append(c.reloadPIDCalls, pid)
	return nil
}

func (c *recordingManagedDaeClient) Suspend(context.Context, bool) error { return nil }

func (c *recordingManagedDaeClient) Sysdump(context.Context) (dae.Sysdump, error) {
	return dae.Sysdump{}, nil
}

func TestManagedDaeServiceReloadUsesHostMainPID(t *testing.T) {
	client := &recordingManagedDaeClient{}
	service := newManagedDaeService(client, &stubHostService{status: host.Status{
		ActiveState: "active",
		MainPID:     4321,
	}})

	if err := service.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if client.reloadCalls != 0 {
		t.Fatalf("无参数 reload 调用次数 = %d，期望 0", client.reloadCalls)
	}
	if len(client.reloadPIDCalls) != 1 || client.reloadPIDCalls[0] != 4321 {
		t.Fatalf("PID reload 调用 = %v，期望 [4321]", client.reloadPIDCalls)
	}
}

func TestManagedDaeServiceReloadFallsBackWhenHostStatusUnavailable(t *testing.T) {
	client := &recordingManagedDaeClient{}
	service := newManagedDaeService(client, &stubHostService{err: errors.New("status unavailable")})

	if err := service.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if client.reloadCalls != 1 {
		t.Fatalf("无参数 reload 调用次数 = %d，期望 1", client.reloadCalls)
	}
	if len(client.reloadPIDCalls) != 0 {
		t.Fatalf("状态不可用时不应调用 PID reload: %v", client.reloadPIDCalls)
	}
}
