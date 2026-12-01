# helm1: a value that never arrives

A **Helm chart** is a folder of templates plus `values.yaml`, the defaults that fill the templates in. `helm template` fills them in and prints the Kubernetes YAML that would be applied. k8slings runs exactly that on your chart (no cluster needed) and then checks the YAML like any other manifest.

In a template, `{{ .Values.replicaCount }}` means "the key `replicaCount` of `values.yaml`". Helm does not complain when a key is missing: it prints nothing in its place, and you find out from the YAML.

The `web` chart should run its Deployment with the replicas that `values.yaml` asks for, and it does not. Make the value arrive.

The chart is the whole folder: you may repair any of its files. `k8slings` only ever runs `helm template` on it. Installing a release, repositories, chart dependencies and OCI registries are not part of these exercises.
