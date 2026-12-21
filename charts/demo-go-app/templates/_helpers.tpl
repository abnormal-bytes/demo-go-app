{{- define "app.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "app.fullname" -}}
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

{{- define "app.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "app.labels" -}}
helm.sh/chart: {{ include "app.chart" . }}
{{ include "app.selectorLabels" . }}
app.kubernetes.io/version: {{ .Values.image.tag | default .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "app.selectorLabels" -}}
app.kubernetes.io/name: {{ include "app.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "app.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "app.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{- define "app.image" -}}
{{- if .Values.image.digest }}
{{- printf "%s@%s" .Values.image.repository .Values.image.digest }}
{{- else }}
{{- printf "%s:%s" .Values.image.repository (default .Chart.AppVersion .Values.image.tag) }}
{{- end }}
{{- end }}

{{/*
GOMEMLIMIT for the app container: the explicit setting, else 90% of a memory
limit written in Mi or Gi, else nothing (the runtime then has no soft limit).
*/}}
{{- define "app.goMemLimit" -}}
{{- if .Values.config.goMemLimit }}
{{- .Values.config.goMemLimit }}
{{- else }}
{{- $limit := toString ((.Values.resources.limits | default dict).memory | default "") }}
{{- if hasSuffix "Mi" $limit }}
{{- printf "%dMiB" (div (mul (int (trimSuffix "Mi" $limit)) 90) 100) }}
{{- else if hasSuffix "Gi" $limit }}
{{- printf "%dMiB" (div (mul (mul (int (trimSuffix "Gi" $limit)) 1024) 90) 100) }}
{{- end }}
{{- end }}
{{- end }}

{{/* The management Service exists when asked for directly or when a ServiceMonitor needs it. */}}
{{- define "app.metaServiceEnabled" -}}
{{- if or .Values.metaService.enabled .Values.metrics.serviceMonitor.enabled }}true{{- end }}
{{- end }}

{{/*
Extra containers (sidecars, migration init containers) start from the chart's
hardened securityContext; anything the container sets itself wins. Usage:
  include "app.hardenedContainers" (dict "root" $ "containers" .Values.sidecars)
*/}}
{{- define "app.hardenedContainers" -}}
{{- $out := list -}}
{{- range .containers -}}
{{- $c := deepCopy . -}}
{{- $_ := set $c "securityContext" (mergeOverwrite (deepCopy $.root.Values.securityContext) (default dict $c.securityContext)) -}}
{{- $out = append $out $c -}}
{{- end -}}
{{- toYaml $out -}}
{{- end }}
