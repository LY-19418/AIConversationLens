import { useEffect } from 'react';
import { BrowserRouter, Route, Routes, useNavigate } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AUTH_REQUIRED_EVENT, ApiError } from './api/client';
import { AppHeader } from './components/layout/AppHeader';
import Workspace from './pages/Workspace';
import Conversations from './pages/Conversations';
import Tasks from './pages/Tasks';
import Settings from './pages/Settings';
import NotFound from './pages/NotFound';
import { ToastHost } from './components/common/ToastHost';
import { RelinkDialogHost } from './components/question/RelinkDialogHost';

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      refetchOnWindowFocus: false,
      staleTime: 15_000,
      retry: (failureCount, error) => {
        if (error instanceof ApiError) {
          // 参数失效与鉴权失败重试没有意义，直接给用户可操作的提示。
          if (error.code === 10005) return false;
          if (error.code >= 20000 && error.code < 30000) return false;
        }
        return failureCount < 1;
      },
    },
  },
});

function AuthRedirect() {
  const navigate = useNavigate();

  useEffect(() => {
    const onAuthRequired = () => {
      navigate('/settings?reason=auth', { replace: false });
    };
    window.addEventListener(AUTH_REQUIRED_EVENT, onAuthRequired);
    return () => window.removeEventListener(AUTH_REQUIRED_EVENT, onAuthRequired);
  }, [navigate]);

  return null;
}

export default function App() {
  return (
    <BrowserRouter>
      <QueryClientProvider client={queryClient}>
        <AuthRedirect />
        <div className="app">
          <AppHeader />
          <main className="app-main">
            <Routes>
              <Route path="/" element={<Workspace />} />
              <Route path="/questions/:id" element={<Workspace />} />
              <Route path="/conversations" element={<Conversations />} />
              <Route path="/tasks" element={<Tasks />} />
              <Route path="/settings" element={<Settings />} />
              <Route path="*" element={<NotFound />} />
            </Routes>
          </main>
          <ToastHost />
          <RelinkDialogHost />
        </div>
      </QueryClientProvider>
    </BrowserRouter>
  );
}
