{{/*
Expand the name of the chart.
*/}}
{{- define "sealos-nm-agent.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "sealos-nm-agent.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "sealos-nm-agent.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "sealos-nm-agent.labels" -}}
helm.sh/chart: {{ include "sealos-nm-agent.chart" . }}
{{ include "sealos-nm-agent.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: sealos-nm
{{- end }}

{{/*
Selector labels
*/}}
{{- define "sealos-nm-agent.selectorLabels" -}}
app.kubernetes.io/name: {{ include "sealos-nm-agent.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
k8s-app: {{ include "sealos-nm-agent.fullname" . }}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "sealos-nm-agent.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (printf "%s-sa" (include "sealos-nm-agent.fullname" .)) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Resolve DB credential Secret name
*/}}
{{- define "sealos-nm-agent.dbSecretName" -}}
{{- $existing := .Values.db.existingSecret | default "" | trim -}}
{{- if $existing }}
{{- $existing }}
{{- else }}
{{- "nm-db-conn-credential" }}
{{- end }}
{{- end }}

{{/*
Resolve agent-env ConfigMap name
*/}}
{{- define "sealos-nm-agent.envConfigMapName" -}}
{{- .Values.agent.envConfigMapName | default "agent-env" }}
{{- end }}

{{/*
Resolve cleanup CronJob name
*/}}
{{- define "sealos-nm-agent.cleanupName" -}}
{{- $fullname := include "sealos-nm-agent.fullname" . -}}
{{- if eq $fullname "sealos-nm-agent" -}}
sealos-nm-cleanup
{{- else -}}
{{- printf "%s-cleanup" $fullname | trunc 52 | trimSuffix "-" -}}
{{- end -}}
{{- end }}

{{/*
Format string or slice value as comma-separated string
*/}}
{{- define "sealos-nm-agent.csvValue" -}}
{{- if kindIs "slice" . -}}
{{- join "," . -}}
{{- else -}}
{{- . | toString -}}
{{- end -}}
{{- end }}
