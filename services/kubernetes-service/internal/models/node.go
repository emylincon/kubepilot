package models

// Node is the normalised representation of a Kubernetes Node.
type Node struct {
	ClusterID      string            `json:"cluster_id"`
	Name           string            `json:"name"`
	Health         string            `json:"health"`
	Status         string            `json:"status"`
	Schedulable    bool              `json:"schedulable"`
	Roles          []string          `json:"roles"`
	KubeletVersion string            `json:"kubelet_version"`
	Conditions     []NodeCondition   `json:"conditions"`
	Capacity       NodeResources     `json:"capacity"`
	Allocatable    NodeResources     `json:"allocatable"`
	Labels         map[string]string `json:"labels"`
	CreatedAt      *string           `json:"created_at"`
}

// NodeCondition is a normalised Kubernetes Node condition entry.
type NodeCondition struct {
	Type               string  `json:"type"`
	Status             string  `json:"status"`
	Reason             string  `json:"reason"`
	Message            string  `json:"message"`
	LastTransitionTime *string `json:"last_transition_time"`
}

// NodeResources holds canonical Kubernetes resource quantity strings for a Node.
type NodeResources struct {
	CPU              string `json:"cpu"`
	Memory           string `json:"memory"`
	Pods             string `json:"pods"`
	EphemeralStorage string `json:"ephemeral_storage"`
}
