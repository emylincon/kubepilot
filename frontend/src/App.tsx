import { Navigate, Route, Routes, useLocation } from 'react-router-dom';

import { AppLayout } from './components/layout/AppLayout';
import { NAVIGATION_ITEMS } from './components/layout/navigation';
import { ClusterScopeProvider } from './hooks/ClusterScopeProvider';
import { ClustersPage } from './pages/ClustersPage';
import { OverviewPage } from './pages/OverviewPage';
import { SectionPlaceholderPage } from './pages/SectionPlaceholderPage';

function FallbackRedirect() {
  const location = useLocation();
  return <Navigate to={{ pathname: '/', search: location.search }} replace />;
}

/**
 * Root KubePilot frontend application rendering the dark-first operations shell
 * with client-side routing and shared cluster/namespace scope.
 */
export function App() {
  return (
    <ClusterScopeProvider>
      <Routes>
        <Route element={<AppLayout />}>
          {NAVIGATION_ITEMS.map((item) => (
            <Route
              key={item.path}
              index={item.path === '/'}
              path={item.path === '/' ? undefined : item.path}
              element={
                item.path === '/' ? (
                  <OverviewPage />
                ) : item.path === '/clusters' ? (
                  <ClustersPage />
                ) : (
                  <SectionPlaceholderPage
                    title={item.label}
                    description={item.description}
                    isComingSoon={item.isComingSoon}
                  />
                )
              }
            />
          ))}
          <Route path="*" element={<FallbackRedirect />} />
        </Route>
      </Routes>
    </ClusterScopeProvider>
  );
}
