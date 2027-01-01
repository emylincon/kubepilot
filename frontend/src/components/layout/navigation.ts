import {
  AlertTriangle,
  BookOpen,
  Bot,
  Boxes,
  LayoutDashboard,
  ScrollText,
  Server,
  Settings,
  type LucideIcon,
} from 'lucide-react';

export interface NavigationItem {
  label: string;
  path: string;
  icon: LucideIcon;
  isComingSoon: boolean;
  description: string;
}

export const NAVIGATION_ITEMS: readonly NavigationItem[] = [
  {
    label: 'Overview',
    path: '/',
    icon: LayoutDashboard,
    isComingSoon: false,
    description: 'Cluster health summary, workload status counts, and recent operational activity.',
  },
  {
    label: 'Clusters',
    path: '/clusters',
    icon: Server,
    isComingSoon: false,
    description: 'Connected Kubernetes clusters, node health, capacity, and version details.',
  },
  {
    label: 'Workloads',
    path: '/workloads',
    icon: Boxes,
    isComingSoon: false,
    description: 'Pods, Deployments, Services, and container health across the selected scope.',
  },
  {
    label: 'AI Assistant',
    path: '/ai-assistant',
    icon: Bot,
    isComingSoon: true,
    description: 'AI-assisted Kubernetes troubleshooting and root cause analysis.',
  },
  {
    label: 'Incidents',
    path: '/incidents',
    icon: AlertTriangle,
    isComingSoon: true,
    description: 'Incident tracking, investigation timelines, and approved remediation workflows.',
  },
  {
    label: 'Logs and Events',
    path: '/logs-events',
    icon: ScrollText,
    isComingSoon: false,
    description: 'Bounded container logs and Kubernetes events for the selected scope.',
  },
  {
    label: 'Knowledge Base',
    path: '/knowledge-base',
    icon: BookOpen,
    isComingSoon: true,
    description: 'Runbooks, operational documentation, and retrieval-augmented troubleshooting.',
  },
  {
    label: 'Settings',
    path: '/settings',
    icon: Settings,
    isComingSoon: true,
    description: 'Cluster connections, LLM provider configuration, and platform preferences.',
  },
];
