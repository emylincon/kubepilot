package models

// WorkloadHealthSummary aggregates Pod and Deployment health counts for a cluster or namespace.
type WorkloadHealthSummary struct {
	ClusterID     string                 `json:"cluster_id"`
	Namespace     string                 `json:"namespace,omitempty"`
	OverallHealth string                 `json:"overall_health"`
	Pods          PodHealthCounts        `json:"pods"`
	Deployments   DeploymentHealthCounts `json:"deployments"`
}

// PodHealthCounts holds aggregated Pod counts by health classification.
type PodHealthCounts struct {
	Total     int `json:"total"`
	Healthy   int `json:"healthy"`
	Degraded  int `json:"degraded"`
	Unhealthy int `json:"unhealthy"`
	Unknown   int `json:"unknown"`
}

// DeploymentHealthCounts holds aggregated Deployment counts by health classification.
type DeploymentHealthCounts struct {
	Total     int `json:"total"`
	Healthy   int `json:"healthy"`
	Degraded  int `json:"degraded"`
	Unhealthy int `json:"unhealthy"`
}
