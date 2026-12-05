import { useEffect } from 'react';
import { App as AntApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import enUS from 'antd/locale/en_US';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider } from 'react-router-dom';
import { getTheme } from './styles/tokens';
import { useTheme } from './stores/theme';
import { configureErrors } from './api/client';
import { router } from './router';
import { language } from './i18n';
const client = new QueryClient({
  defaultOptions: {
    // 页面重新挂载或启用查询时更新，刷新期间继续显示查询缓存。
    queries: { retry: false, staleTime: 0, refetchOnWindowFocus: false },
  },
});
function RoutedContent() {
  const { message } = AntApp.useApp();
  useEffect(() => {
    configureErrors((text) => void message.error(text));
  }, [message]);
  return <RouterProvider router={router} />;
}
export default function App() {
  const { mode, systemDark } = useTheme();
  const dark = mode === 'dark' || (mode === 'system' && systemDark);
  useEffect(() => {
    document.body.classList.toggle('panel-theme-dark', dark);
    document.body.classList.toggle('panel-theme-light', !dark);
    document.documentElement.style.colorScheme = dark ? 'dark' : 'light';
  }, [dark]);
  return (
    <ConfigProvider
      locale={language === 'en' ? enUS : zhCN}
      theme={getTheme(dark)}
    >
      <AntApp>
        <QueryClientProvider client={client}>
          <RoutedContent />
        </QueryClientProvider>
      </AntApp>
    </ConfigProvider>
  );
}
