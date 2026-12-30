for (const goarch of ["amd64", "arm64"]) {
  const image = sysext.build({
    name: "yeet-base",
    description: "Shared systemd integration for Yeet updates",
    platform: "linux",
    goarch,
    verity: true,
    imageModes: {
      "usr/libexec/techaro/yeet/update": 0o755,
      "usr/libexec/techaro/yeet/activate-sysext": 0o755,
    },
    build: ({ out }) => {
      for (const unit of ["yeet-sysupdate@.service", "yeet-sysupdate@.timer"]) {
        file.install(`base/${unit}`, `${out}/usr/lib/systemd/system/${unit}`);
      }
      for (const helper of ["update", "activate-sysext"]) {
        file.install(
          `base/${helper}`,
          `${out}/usr/libexec/techaro/yeet/${helper}`,
        );
      }
      file.symlink(
        "/usr/libexec/techaro/yeet/activate-sysext",
        `${out}/usr/lib/yeet/activate-sysext`,
      );
    },
  });

  if (image) {
    log.println(image);
  }
}
