package tasks

// OnActivity 订阅任务运行期活动（心跳、Trace 写入、Live 实时事件）。
// 回调可能在运行时持有者锁或存储调用路径上同步触发：必须快速、非阻塞，且不得同步回调 Runtime。
func (s *Service) OnActivity(fn func(id string)) func() {
	s.activityMu.Lock()
	defer s.activityMu.Unlock()
	if s.activityFns == nil {
		s.activityFns = map[int]func(string){}
	}
	s.activityN++
	k := s.activityN
	s.activityFns[k] = fn
	return func() {
		s.activityMu.Lock()
		delete(s.activityFns, k)
		s.activityMu.Unlock()
	}
}

// EmitActivity 供宿主（如 Live 事件桥接）在观察到任务运行期进展时广播活动心跳。
func (s *Service) EmitActivity(id string) {
	s.emitActivity(id)
}

func (s *Service) emitActivity(id string) {
	if s == nil {
		return
	}
	s.activityMu.Lock()
	if len(s.activityFns) == 0 {
		s.activityMu.Unlock()
		return
	}
	fns := make([]func(string), 0, len(s.activityFns))
	for _, fn := range s.activityFns {
		fns = append(fns, fn)
	}
	s.activityMu.Unlock()
	for _, fn := range fns {
		fn(id)
	}
}
