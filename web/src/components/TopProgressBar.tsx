import { useEffect, useRef, useState } from 'react';
import { useIsFetching } from '@tanstack/react-query';
import { useLocation } from 'react-router-dom';
import { Skeleton } from 'antd';
import './TopProgressBar.css';

// 跟踪路由级 Suspense 懒加载状态，与页面首次加载查询配合驱动顶部进度条。
let suspenseActive = 0;
const suspenseListeners = new Set<() => void>();

function notifySuspense() {
  for (const listener of suspenseListeners) listener();
}

export function RouteLoadingFallback() {
  useEffect(() => {
    suspenseActive += 1;
    notifySuspense();
    return () => {
      suspenseActive = Math.max(0, suspenseActive - 1);
      notifySuspense();
    };
  }, []);
  return <Skeleton active />;
}

export default function TopProgressBar() {
  const location = useLocation();
  const routeKey = `${location.pathname}${location.search}`;
  const isFirstRender = useRef(true);
  const [navLoading, setNavLoading] = useState(false);
  const [suspending, setSuspending] = useState(() => suspenseActive > 0);
  const containerRef = useRef<HTMLDivElement>(null);
  const barRef = useRef<HTMLDivElement>(null);
  const progressRef = useRef(0);
  const activeVisibleRef = useRef(false);

  // 仅统计尚未拿到首屏数据的查询，避免仪表盘/WAF 等后台定时轮询导致进度条反复闪烁。
  const pendingInitialFetches = useIsFetching({
    predicate: (query) =>
      query.state.status === 'pending' &&
      query.state.fetchStatus === 'fetching',
  });

  useEffect(() => {
    const sync = () => setSuspending(suspenseActive > 0);
    suspenseListeners.add(sync);
    return () => {
      suspenseListeners.delete(sync);
    };
  }, []);

  useEffect(() => {
    if (isFirstRender.current) {
      isFirstRender.current = false;
      return;
    }
    const startTimer = window.setTimeout(() => setNavLoading(true), 0);
    const endTimer = window.setTimeout(() => setNavLoading(false), 160);
    return () => {
      window.clearTimeout(startTimer);
      window.clearTimeout(endTimer);
    };
  }, [routeKey]);

  const loading = navLoading || suspending || pendingInitialFetches > 0;

  useEffect(() => {
    const container = containerRef.current;
    const bar = barRef.current;
    if (!container || !bar) return;

    const applyProgress = (value: number) => {
      progressRef.current = value;
      bar.style.width = `${value}%`;
      container.setAttribute('aria-valuenow', String(Math.round(value)));
    };

    if (loading) {
      activeVisibleRef.current = true;
      container.classList.remove('panel-top-progress--reset');
      container.classList.add('panel-top-progress--visible');
      container.setAttribute('aria-hidden', 'false');
      if (progressRef.current <= 18 || progressRef.current >= 95) {
        applyProgress(22);
      }
      const trickle = window.setInterval(() => {
        if (progressRef.current >= 92) return;
        const step = Math.max(1.2, (92 - progressRef.current) * 0.16);
        applyProgress(Math.min(92, progressRef.current + step));
      }, 180);
      return () => window.clearInterval(trickle);
    }

    if (!activeVisibleRef.current) return;
    applyProgress(100);
    const hideTimer = window.setTimeout(() => {
      container.classList.remove('panel-top-progress--visible');
      container.setAttribute('aria-hidden', 'true');
      activeVisibleRef.current = false;
    }, 180);
    const resetTimer = window.setTimeout(() => {
      container.classList.add('panel-top-progress--reset');
      applyProgress(0);
    }, 420);
    return () => {
      window.clearTimeout(hideTimer);
      window.clearTimeout(resetTimer);
    };
  }, [loading]);

  return (
    <div
      ref={containerRef}
      className="panel-top-progress"
      role="progressbar"
      aria-hidden="true"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={0}
    >
      <div ref={barRef} className="panel-top-progress__bar" />
    </div>
  );
}
