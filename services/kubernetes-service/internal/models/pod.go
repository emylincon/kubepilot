package models

// Pod is the normalised representation of a Kubernetes Pod.
type Pod struct {
	ClusterID      string            `json:"cluster_id"`
	Name           string            `json:"name"`
	Namespace      string            `json:"namespace"`
	Phase          string            `json:"phase"`
	Status         string            `json:"status"`
	Health         string            `json:"health"`
	Reason         string            `json:"reason,omitempty"`
	Message        string            `json:"message,omitempty"`
	NodeName       string            `json:"node_name"`
	RestartCount   int32             `json:"restart_count"`
	Containers     []PodContainer    `json:"containers"`
	InitContainers []PodContainer    `json:"init_containers"`
	Labels         map[string]string `json:"labels"`
	CreatedAt      *string           `json:"created_at"`
}

// PodContainer is the normalised representation of a container or init container within a Pod.
type PodContainer struct {
	Name         string                `json:"name"`
	Image        string                `json:"image"`
	Ready        bool                  `json:"ready"`
	RestartCount int32                 `json:"restart_count"`
	State        string                `json:"state"`
	StateReason  string                `json:"state_reason,omitempty"`
	StateMessage string                `json:"state_message,omitempty"`
	Termination  *ContainerTermination `json:"termination,omitempty"`
	Resources    ContainerResources    `json:"resources"`
}

// ContainerTermination holds termination details from a container's current or last terminated state.
type ContainerTermination struct {
	ExitCode   int32   `json:"exit_code"`
	Reason     string  `json:"reason,omitempty"`
	Message    string  `json:"message,omitempty"`
	FinishedAt *string `json:"finished_at,omitempty"`
}

// ContainerResources holds canonical Kubernetes resource requests and limits for a container.
type ContainerResources struct {
	Requests ResourceQuantities `json:"requests"`
	Limits   ResourceQuantities `json:"limits"`
}

// ResourceQuantities holds canonical CPU and memory quantity strings.
type ResourceQuantities struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
}
