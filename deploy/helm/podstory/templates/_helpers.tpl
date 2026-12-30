{{- define "podstory.name" -}}
{{- if contains "podstory" .Release.Name }}{{ .Release.Name | trunc 50 | trimSuffix "-" }}{{ else }}{{ printf "%s-podstory" (.Release.Name | trunc 40 | trimSuffix "-") }}{{ end }}
{{- end }}

{{- define "podstory.selector" -}}
app.kubernetes.io/name: podstory
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "podstory.labels" -}}
{{ include "podstory.selector" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version }}
{{- end }}
