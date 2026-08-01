package app

import "context"

// managedDaeClient 是面板在主机服务管理器之外直接调用的 dae CLI 契约。
// Validate 供配置事务使用，ReloadPID 让 systemd/procd 管理的无 pidfile 进程
// 仍可无损重载。
type managedDaeClient interface {
	DaeService
	Validate(ctx context.Context, configPath string) error
	ReloadPID(ctx context.Context, pid int) error
}

// managedDaeService 为所有 dae reload 入口补上主机服务记录的 MainPID。
// 配置保存、存档恢复、手动重载和订阅定时刷新都复用同一个实例，因此不能只
// 在某一个 HTTP handler 里特判。
type managedDaeService struct {
	managedDaeClient
	host HostService
}

func newManagedDaeService(client managedDaeClient, hostService HostService) *managedDaeService {
	return &managedDaeService{managedDaeClient: client, host: hostService}
}

func (s *managedDaeService) Reload(ctx context.Context) error {
	if s.host != nil {
		status, err := s.host.Status(ctx)
		if err == nil && status.ActiveState == "active" && status.MainPID > 0 {
			return s.managedDaeClient.ReloadPID(ctx, status.MainPID)
		}
	}
	// 保留原有退路：定制部署没有可用的服务后端或状态查询失败时，仍允许 dae
	// 自己通过默认 pidfile 发现进程。
	return s.managedDaeClient.Reload(ctx)
}

var _ managedDaeClient = (*managedDaeService)(nil)
