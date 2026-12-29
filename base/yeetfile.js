for (const goarch of ["amd64", "arm64"]) {
  const image = sysext.build({
    name: "yeet-base",
    description: "Shared systemd integration for Yeet updates",
    platform: "linux",
    goarch,
    verity: true,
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
      $`mkdir -p ${out}/usr/lib/yeet`;
      $`ln -s /usr/libexec/techaro/yeet/activate-sysext ${out}/usr/lib/yeet/activate-sysext`;
    },
  });

  if (image) {
    log.println(image);
  }
}
