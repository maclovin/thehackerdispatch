{{- define "thehackerdispatch.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "thehackerdispatch.fullname" -}}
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

{{- define "thehackerdispatch.selectorLabels" -}}
app.kubernetes.io/name: {{ include "thehackerdispatch.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "thehackerdispatch.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "thehackerdispatch.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "thehackerdispatch.postgresql" -}}
{{- printf "%s-postgresql" (include "thehackerdispatch.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "thehackerdispatch.secrets" -}}
{{- $secrets := list (required "existingSecret is required" .Values.existingSecret) }}
{{- if .Values.postgresql.enabled }}
{{- $secrets = append $secrets (required "postgresql.existingSecret is required" .Values.postgresql.existingSecret) }}
{{- else }}
{{- $secrets = append $secrets (default .Values.existingSecret .Values.database.existingSecret) }}
{{- end }}
{{- $secrets | uniq | join "," }}
{{- end }}
