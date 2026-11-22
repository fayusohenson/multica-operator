{{- define "multica-operator.name" -}}
{{- .Chart.Name -}}
{{- end -}}

{{- define "multica-operator.fullname" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "multica-operator.labels" -}}
app.kubernetes.io/name: {{ include "multica-operator.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/part-of: {{ include "multica-operator.name" . }}
{{- end -}}
