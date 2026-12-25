import { useState } from 'react';

import { AppLayout, type NavigationSection } from './components/layout/AppLayout';

/**
 * Root KubePilot frontend application rendering the dark-first operations shell.
 */
export function App() {
  const [activeSection, setActiveSection] = useState<NavigationSection>('Overview');

  return (
    <AppLayout activeSection={activeSection} onSelectSection={setActiveSection}>
      <section className="space-y-4">
        <h1 className="text-2xl font-semibold tracking-tight text-slate-50">{activeSection}</h1>
        <p className="max-w-2xl text-sm text-slate-400">
          {activeSection} view is not connected to a backend yet. Cluster telemetry, workloads, and
          AI-assisted investigations will appear here in upcoming phases.
        </p>
      </section>
    </AppLayout>
  );
}
