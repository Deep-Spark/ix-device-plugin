{{/*
Expand the name of the chart.
*/}}
{{- define "ix-device-plugin.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "ix-device-plugin.fullname" -}}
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
{{- define "ix-device-plugin.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "ix-device-plugin.labels" -}}
helm.sh/chart: {{ include "ix-device-plugin.chart" . }}
{{ include "ix-device-plugin.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "ix-device-plugin.selectorLabels" -}}
app.kubernetes.io/name: {{ include "ix-device-plugin.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "ix-device-plugin.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "ix-device-plugin.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
ix-feature-discovery name
*/}}
{{- define "ix-feature-discovery.name" -}}
{{- .Values.ixfd.name | default "ix-feature-discovery" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
ix-feature-discovery fully qualified name (with release prefix)
*/}}
{{- define "ix-feature-discovery.fullname" -}}
{{- printf "%s-%s" .Release.Name (.Values.ixfd.name | default "ix-feature-discovery") | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
ix-feature-discovery common labels
*/}}
{{- define "ix-feature-discovery.labels" -}}
helm.sh/chart: {{ include "ix-device-plugin.chart" . }}
{{ include "ix-feature-discovery.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
ix-feature-discovery selector labels
*/}}
{{- define "ix-feature-discovery.selectorLabels" -}}
app.kubernetes.io/name: {{ include "ix-feature-discovery.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
ix-feature-discovery service account name
*/}}
{{- define "ix-feature-discovery.serviceAccountName" -}}
{{- printf "%s-sa" (include "ix-feature-discovery.fullname" .) }}
{{- end }}

{{/*
ix-feature-discovery container image
Falls back to the main image values when ixfd.image fields are empty.
*/}}
{{- define "ix-feature-discovery.image" -}}
{{- $repo := .Values.ixfd.image.repository | default .Values.image.repository -}}
{{- $tag := .Values.ixfd.image.tag | default .Values.image.tag | default .Chart.AppVersion -}}
{{- printf "%s:%s" $repo $tag -}}
{{- end }}

{{/*
ix-feature-discovery image pull policy
Falls back to the main image pull policy when ixfd.image.pullPolicy is empty.
*/}}
{{- define "ix-feature-discovery.imagePullPolicy" -}}
{{- .Values.ixfd.image.pullPolicy | default .Values.image.pullPolicy }}
{{- end }}
