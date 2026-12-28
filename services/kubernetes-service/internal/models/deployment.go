package models

// Deployment is the normalised representation of a Kubernetes Deployment.
type Deployment struct {
	ClusterID           string                `json:"cluster_id"`
	Name                string                `json:"name"`
	Namespace           string                `json:"namespace"`
	Replicas            int32                 `json:"replicas"`
	ReadyReplicas       int32                 `json:"ready_replicas"`
	AvailableReplicas   int32                 `json:"available_replicas"`
	UpdatedReplicas     int32                 `json:"updated_replicas"`
	UnavailableReplicas int32                 `json:"unavailable_replicas"`
	Health              string                `json:"health"`
	Strategy            string                `json:"strategy"`
	Images              []string              `json:"images"`
	Conditions          []DeploymentCondition `json:"conditions"`
	Labels              map[string]string     `json:"labels"`
	CreatedAt           *string               `json:"created_at"`
}

// DeploymentCondition is a normalised Kubernetes Deployment status condition.
type DeploymentCondition struct {
	Type               string  `json:"type"`
	Status             string  `json:"status"`
	Reason             string  `json:"reason,omitempty"`
	Message            string  `json:"message,omitempty"`
	LastTransitionTime *string `json:"last_transition_time,omitempty"`
}

// DeploymentHistory holds the ReplicaSet rollout history for a Deployment.
type DeploymentHistory struct {
	ClusterID       string               `json:"cluster_id"`
	Deployment      string               `json:"deployment"`
	Namespace       string               `json:"namespace"`
	CurrentRevision int64                `json:"current_revision"`
	Revisions       []DeploymentRevision `json:"revisions"`
}

// DeploymentRevision is a single ReplicaSet revision in a Deployment's rollout history.
type DeploymentRevision struct {
	Revision          int64    `json:"revision"`
	ReplicaSet        string   `json:"replica_set"`
	Images            []string `json:"images"`
	Replicas          int32    `json:"replicas"`
	ReadyReplicas     int32    `json:"ready_replicas"`
	AvailableReplicas int32    `json:"available_replicas"`
	IsCurrent         bool     `json:"is_current"`
	CreatedAt         *string  `json:"created_at"`
}
