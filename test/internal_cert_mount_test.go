package test

import (
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	corev1 "k8s.io/api/core/v1"
)

const internalCertDir = "/etc/neuvector/certs/internal/"

// internalCertMounts renders a template and returns the volumeMounts of the
// main container that use the "internal-cert" volume, plus the volume itself.
func internalCertMounts(t *testing.T, values map[string]string, template string) ([]corev1.VolumeMount, *corev1.SecretVolumeSource) {
	t.Helper()
	options := &helm.Options{SetValues: values}
	out := helm.RenderTemplate(t, options, "../charts/core", nvRel, []string{template})

	var mounts []corev1.VolumeMount
	var vol *corev1.SecretVolumeSource
	for _, doc := range splitYaml(out) {
		var w podWorkload
		helm.UnmarshalK8SYaml(t, doc, &w)
		if w.Kind != "Deployment" && w.Kind != "DaemonSet" {
			continue
		}
		for _, v := range w.Spec.Template.Spec.Volumes {
			if v.Name == "internal-cert" {
				vol = v.Secret
			}
		}
		for _, c := range w.Spec.Template.Spec.Containers {
			for _, m := range c.VolumeMounts {
				if m.Name == "internal-cert" {
					mounts = append(mounts, m)
				}
			}
		}
	}
	return mounts, vol
}

func TestInternalCertMountAsDirectory(t *testing.T) {
	templates := map[string]string{
		"templates/controller-deployment.yaml": "controller.internal.certificate",
		"templates/enforcer-daemonset.yaml":    "enforcer.internal.certificate",
	}
	for template, prefix := range templates {
		base := map[string]string{"autoGenerateCert": "false", "internal.certmanager.enabled": "true"}
		with := func(extra map[string]string) map[string]string {
			v := map[string]string{}
			for k, val := range base {
				v[k] = val
			}
			for k, val := range extra {
				v[k] = val
			}
			return v
		}

		t.Run(template+"/default keeps the per-file subPath mounts", func(t *testing.T) {
			mounts, vol := internalCertMounts(t, with(nil), template)
			if len(mounts) != 3 {
				t.Fatalf("got %d internal-cert mounts, want 3", len(mounts))
			}
			for _, m := range mounts {
				if m.SubPath == "" {
					t.Errorf("mount %s must use a subPath by default", m.MountPath)
				}
			}
			if vol == nil || len(vol.Items) != 0 {
				t.Errorf("default volume must not map items, got %+v", vol)
			}
		})

		t.Run(template+"/mountAsDirectory mounts the secret as one directory", func(t *testing.T) {
			mounts, vol := internalCertMounts(t, with(map[string]string{prefix + ".mountAsDirectory": "true"}), template)
			if len(mounts) != 1 {
				t.Fatalf("got %d internal-cert mounts, want 1", len(mounts))
			}
			if mounts[0].MountPath != internalCertDir || mounts[0].SubPath != "" || !mounts[0].ReadOnly {
				t.Errorf("unexpected mount %+v", mounts[0])
			}
			want := map[string]string{"tls.key": "cert.key", "tls.crt": "cert.pem", "ca.crt": "ca.cert"}
			if vol == nil || len(vol.Items) != len(want) {
				t.Fatalf("unexpected volume %+v", vol)
			}
			for _, it := range vol.Items {
				if want[it.Key] != it.Path {
					t.Errorf("item %s maps to %s, want %s", it.Key, it.Path, want[it.Key])
				}
			}
		})

		t.Run(template+"/mountAsDirectory honours custom file names", func(t *testing.T) {
			_, vol := internalCertMounts(t, with(map[string]string{
				prefix + ".mountAsDirectory": "true",
				prefix + ".keyFile":          "my.key",
				prefix + ".pemFile":          "my.pem",
				prefix + ".caFile":           "my-ca.pem",
			}), template)
			want := map[string]string{"my.key": "cert.key", "my.pem": "cert.pem", "my-ca.pem": "ca.cert"}
			if vol == nil || len(vol.Items) != len(want) {
				t.Fatalf("unexpected volume %+v", vol)
			}
			for _, it := range vol.Items {
				if want[it.Key] != it.Path {
					t.Errorf("item %s maps to %s, want %s", it.Key, it.Path, want[it.Key])
				}
			}
		})

		t.Run(template+"/mountAsDirectory without a custom secret changes nothing", func(t *testing.T) {
			// Built-in certificates: no internal-cert secret volume, so the option has no effect.
			mounts, vol := internalCertMounts(t, map[string]string{prefix + ".mountAsDirectory": "true"}, template)
			if len(mounts) != 0 || vol != nil {
				t.Errorf("got mounts %v volume %+v, want none", mounts, vol)
			}
		})
	}
}
