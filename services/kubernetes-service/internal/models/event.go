package models

// EventFilter holds validated event-specific filter parameters for listing Kubernetes events.
type EventFilter struct {
	InvolvedKind string
	InvolvedName string
	Type         string
}

// EventInvolvedObject identifies the Kubernetes object that an event pertains to.
type EventInvolvedObject struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Namespace  string `json:"namespace,omitempty"`
	UID        string `json:"uid,omitempty"`
	APIVersion string `json:"api_version,omitempty"`
	FieldPath  string `json:"field_path,omitempty"`
}

// EventSource identifies the component and host that reported an event.
type EventSource struct {
	Component string `json:"component,omitempty"`
	Host      string `json:"host,omitempty"`
}

// Event is the normalised representation of a Kubernetes core/v1 Event.
type Event struct {
	ClusterID      string              `json:"cluster_id"`
	Name           string              `json:"name"`
	Namespace      string              `json:"namespace"`
	Type           string              `json:"type"`
	Reason         string              `json:"reason"`
	Message        string              `json:"message"`
	Count          int32               `json:"count"`
	FirstTimestamp *string             `json:"first_timestamp,omitempty"`
	LastTimestamp  *string             `json:"last_timestamp,omitempty"`
	InvolvedObject EventInvolvedObject `json:"involved_object"`
	Source         EventSource         `json:"source"`
}
