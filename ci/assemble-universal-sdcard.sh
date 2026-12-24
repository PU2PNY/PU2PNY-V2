#!/usr/bin/env bash
# Assemble ONE universal Raspberry Pi SD image (32-bit + 64-bit multi-kernel, single ARMv6hf rootfs).
# Boots natively on:
#   - Raspberry Pi Zero / Zero W (32-bit ARMv6 kernel.img)
#   - Raspberry Pi 2 (32-bit ARMv7 kernel7.img)
#   - Raspberry Pi 3 / Zero 2 W / Pi 4 / Pi 400 / CM4 / Pi 5 (64-bit ARM64 kernel8.img with CONFIG_COMPAT=y)
set -euo pipefail

BR_DIR="$1"        # e.g. $GITHUB_WORKSPACE/br
REPO_DIR="$2"      # e.g. $GITHUB_WORKSPACE
WORK_DIR="$3"      # e.g. $RUNNER_TEMP/multi-kernel
OUT_IMG="$4"       # e.g. $GITHUB_WORKSPACE/out/pu2pny-v2-universal.img

TARGET_DIR="$BR_DIR/output/target"
IMAGES_DIR="$BR_DIR/output/images"
HOST_BIN="$BR_DIR/output/host/bin"
HOST_SBIN="$BR_DIR/output/host/sbin"

mkdir -p "$WORK_DIR/boot" "$WORK_DIR/src" "$WORK_DIR/genimage-tmp"

# 1. Locate the exact pinned Raspberry Pi Linux 6.6 tarball already downloaded by Buildroot
KTAR=$(find "$BR_DIR/dl/linux" -maxdepth 2 -name 'linux-*.tar.gz' | head -n1)
test -s "$KTAR"
echo "Using pinned kernel source: $KTAR"
tar -xf "$KTAR" -C "$WORK_DIR/src" --strip-components=1
KSRC="$WORK_DIR/src"

# 2. Populate FAT32 boot staging directory with rpi-firmware (bootcode.bin, start*.elf, fixup*.dat, overlays/)
cp -a "$IMAGES_DIR/rpi-firmware/"* "$WORK_DIR/boot/"
# Copy universal config.txt and clean cmdline.txt (NO serial console!)
cp "$REPO_DIR/buildroot/v2-universal/config.txt" "$WORK_DIR/boot/config.txt"
cp "$REPO_DIR/buildroot/v2-universal/cmdline.txt" "$WORK_DIR/boot/cmdline.txt"

# 3. Copy Pi Zero / Zero W 32-bit ARMv6 kernel & DTB built by Buildroot (zImage -> kernel.img)
cp "$IMAGES_DIR/zImage" "$WORK_DIR/boot/kernel.img"
find "$IMAGES_DIR" -maxdepth 3 -name 'bcm27*.dtb' -exec cp -f {} "$WORK_DIR/boot/" \;

# Helper to build additional Raspberry Pi kernels from the exact same Linux 6.6 source
build_kernel() {
	local arch="$1"
	local cross="$2"
	local defcfg="$3"
	local img_target="$4"
	local out_name="$5"
	local build_dir="$WORK_DIR/build-$out_name"
	mkdir -p "$build_dir"

	echo "=== Building $out_name (ARCH=$arch, $defcfg) ==="
	make -C "$KSRC" O="$build_dir" ARCH="$arch" CROSS_COMPILE="$cross" "$defcfg"
	if [ "$arch" = "arm64" ]; then
		# Guarantee 32-bit ARMv6hf userland compatibility (AArch32 EL0) on 64-bit kernels!
		"$KSRC/scripts/config" --file "$build_dir/.config" \
			--enable CONFIG_COMPAT \
			--enable CONFIG_ARMV8_DEPRECATED \
			--enable CONFIG_SWP_EMULATION \
			--enable CONFIG_CP15_BARRIER_EMULATION \
			--enable CONFIG_SETEND_EMULATION
		make -C "$KSRC" O="$build_dir" ARCH="$arch" CROSS_COMPILE="$cross" olddefconfig
		grep -qx 'CONFIG_COMPAT=y' "$build_dir/.config"
	fi

	make -C "$KSRC" O="$build_dir" ARCH="$arch" CROSS_COMPILE="$cross" -j"$(nproc)" "$img_target" modules dtbs
	cp "$build_dir/arch/$arch/boot/$img_target" "$WORK_DIR/boot/$out_name"
	make -C "$KSRC" O="$build_dir" ARCH="$arch" CROSS_COMPILE="$cross" INSTALL_MOD_PATH="$TARGET_DIR" INSTALL_MOD_STRIP=1 modules_install

	# Copy all built Raspberry Pi DTBs (broadcom/bcm27*.dtb) into boot partition
	find "$build_dir/arch/$arch/boot/dts" -name 'bcm27*.dtb' -exec cp -f {} "$WORK_DIR/boot/" \;
	# Copy any newly built overlays if missing
	if [ -d "$build_dir/arch/$arch/boot/dts/overlays" ]; then
		mkdir -p "$WORK_DIR/boot/overlays"
		find "$build_dir/arch/$arch/boot/dts/overlays" -name '*.dtbo' -exec cp -n {} "$WORK_DIR/boot/overlays/" \;
	fi
}

# Build 32-bit ARMv7 (Pi 2), 32-bit ARMv7 LPAE (Pi 4 fallback), and 64-bit ARM64 (Pi 3 / Zero 2 W / Pi 4 / Pi 5)
build_kernel arm   arm-linux-gnueabihf-  bcm2709_defconfig zImage kernel7.img
build_kernel arm   arm-linux-gnueabihf-  bcm2711_defconfig zImage kernel7l.img
build_kernel arm64 aarch64-linux-gnu-    bcm2711_defconfig Image  kernel8.img

# Verify all 4 kernels and key DTBs exist
for k in kernel.img kernel7.img kernel7l.img kernel8.img; do
	test -s "$WORK_DIR/boot/$k"
done
for dtb in bcm2708-rpi-zero-w.dtb bcm2710-rpi-zero-2-w.dtb bcm2710-rpi-3-b-plus.dtb bcm2711-rpi-4-b.dtb; do
	test -s "$WORK_DIR/boot/$dtb"
done
test -s "$WORK_DIR/boot/bootcode.bin"
test -s "$WORK_DIR/boot/start.elf"
test -s "$WORK_DIR/boot/start4.elf"
test -s "$WORK_DIR/boot/overlays/disable-bt.dtbo"
! grep -Eq 'console=(ttyAMA0|serial0)' "$WORK_DIR/boot/cmdline.txt"

# Strip kernel source build symlinks inside /lib/modules to save space & avoid broken symlinks
find "$TARGET_DIR/lib/modules" -maxdepth 2 \( -name build -o -name source \) -exec rm -rf {} +

echo "=== Running depmod for every installed kernel tree ==="
for mdir in "$TARGET_DIR/lib/modules"/*; do
	[ -d "$mdir" ] || continue
	kver=$(basename "$mdir")
	echo "depmod: $kver"
	depmod -a -b "$TARGET_DIR" "$kver" || true
done
ls -la "$TARGET_DIR/lib/modules"

# 4. Rebuild ext4 rootfs image with all merged kernel modules and clean root:root ownership
ROOTFS_SIZE=$(sed -n 's/^BR2_TARGET_ROOTFS_EXT2_SIZE="\(.*\)"/\1/p' "$BR_DIR/.config")
ROOTFS_SIZE="${ROOTFS_SIZE:-384M}"
rm -rf "$WORK_DIR/rootfs-stage" "$WORK_DIR/rootfs.ext4"
cp -a "$TARGET_DIR" "$WORK_DIR/rootfs-stage"
# Keep single init owner (S50pu2pny manages mosquitto, dnsmasq-ap, hostapd, and opt-in dropbear)
rm -f "$WORK_DIR/rootfs-stage/etc/init.d/S50dropbear" \
      "$WORK_DIR/rootfs-stage/etc/init.d/S50mosquitto" \
      "$WORK_DIR/rootfs-stage/etc/init.d/S80dnsmasq"
sudo chown -R 0:0 "$WORK_DIR/rootfs-stage"
sudo "$HOST_SBIN/mkfs.ext4" -d "$WORK_DIR/rootfs-stage" -r 1 -N 0 -m 5 -L "pu2pny-root" -O ^64bit "$WORK_DIR/rootfs.ext4" "$ROOTFS_SIZE"
sudo chown "$(id -u):$(id -g)" "$WORK_DIR/rootfs.ext4"
sudo rm -rf "$WORK_DIR/rootfs-stage"
e2fsck -fn "$WORK_DIR/rootfs.ext4"

# 5. Assemble FAT32 boot partition (128M) + ext4 rootfs into ONE universal MBR SD image
cat > "$WORK_DIR/genimage.cfg" <<EOF
image boot.vfat {
	vfat {
		label = "PU2PNYBOOT"
		extraargs = "-F 32"
	}
	size = 128M
	mountpoint = "/"
}

image sdcard.img {
	hdimage {}
	partition boot {
		partition-type = 0xC
		bootable = "true"
		image = "boot.vfat"
	}
	partition rootfs {
		partition-type = 0x83
		image = "rootfs.ext4"
	}
}
EOF

mkdir -p "$WORK_DIR/out"
PATH="$HOST_BIN:$HOST_SBIN:$PATH" genimage \
	--rootpath "$WORK_DIR/boot" \
	--tmppath "$WORK_DIR/genimage-tmp" \
	--inputpath "$WORK_DIR" \
	--outputpath "$WORK_DIR/out" \
	--config "$WORK_DIR/genimage.cfg"

mkdir -p "$(dirname "$OUT_IMG")"
cp "$WORK_DIR/out/sdcard.img" "$OUT_IMG"
sfdisk --json "$OUT_IMG"
echo "UNIVERSAL_SDCARD_ASSEMBLED: $OUT_IMG"
