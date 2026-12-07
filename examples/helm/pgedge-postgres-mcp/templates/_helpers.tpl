{{/*
Expand the name of the chart.
*/}}
{{- define "pgedge-postgres-mcp.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "pgedge-postgres-mcp.fullname" -}}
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
{{- define "pgedge-postgres-mcp.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "pgedge-postgres-mcp.labels" -}}
helm.sh/chart: {{ include "pgedge-postgres-mcp.chart" . }}
{{ include "pgedge-postgres-mcp.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "pgedge-postgres-mcp.selectorLabels" -}}
app.kubernetes.io/name: {{ include "pgedge-postgres-mcp.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "pgedge-postgres-mcp.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "pgedge-postgres-mcp.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
The server's data directory, which is the mount point of the data volume.
*/}}
{{- define "pgedge-postgres-mcp.dataDir" -}}
/var/lib/pgedge/mcp-server
{{- end }}

{{/*
Whether the server uses the knowledgebase built into its image.
*/}}
{{- define "pgedge-postgres-mcp.builtInKnowledgebase" -}}
{{- if and .Values.server.knowledgebase.enabled .Values.server.knowledgebase.useBuiltIn }}true{{ end }}
{{- end }}

{{/*
The server image. An empty tag means the chart's appVersion, with the
-with-kb suffix when the built-in knowledgebase is in use.
*/}}
{{- define "pgedge-postgres-mcp.serverImage" -}}
{{- $tag := .Values.server.image.tag }}
{{- if not $tag }}
{{- $tag = .Chart.AppVersion }}
{{- if include "pgedge-postgres-mcp.builtInKnowledgebase" . }}
{{- $tag = printf "%s-with-kb" $tag }}
{{- end }}
{{- end }}
{{- printf "%s:%s" .Values.server.image.repository $tag }}
{{- end }}
