#!/bin/sh
# PU2PNY-V2 Orange Pi — Buildroot post-build script.
# Configures extlinux.conf (keeping MMDVM UART free from kernel console on Zero 2W),
# enforces single init owner (S50pu2pny), and prepares genimage.cfg for 8 KiB U-Boot SPL + GPT ext4.
set -eu

BOARD_ID="${PU2PNY_ORANGEPI_BOARD:-orangepi-zero}"

linux_image() {
	if grep -Eq "^BR2_LINUX_KERNEL_UIMAGE=y$" "${BR2_CONFIG}"; then
		echo "uImage"
	elif grep -Eq "^BR2_LINUX_KERNEL_IMAGE=y$" "${BR2_CONFIG}"; then
		echo "Image"
	elif grep -Eq "^BR2_LINUX_KERNEL_IMAGEGZ=y$" "${BR2_CONFIG}"; then
		echo "Image.gz"
	else
		echo "zImage"
	fi
}

PARTUUID="$("${HOST_DIR}/bin/uuidgen")"
KIMG="$(linux_image)"

# On Orange Pi Zero 2W, UART0 is wired to 40-pin header pins 8/10 (MMDVM_HS HAT!).
# NEVER attach Linux kernel console to ttyS0 on Zero 2W!
# On Zero/LTS and Zero 3, UART0 is on the separate 3-pin debug header, while MMDVM uses UART1/UART5.
if [ "${BOARD_ID}" = "orangepi-zero2w" ]; then
	CONSOLE_ARG=""
else
	CONSOLE_ARG="console=ttyS0,115200 "
fi

install -d "${TARGET_DIR}/boot/extlinux"
cat > "${TARGET_DIR}/boot/extlinux/extlinux.conf" <<EOF
LABEL pu2pny-v2
  kernel /boot/${KIMG}
  devicetreedir /boot
  append root=PARTUUID=${PARTUUID} rootwait ${CONSOLE_ARG}rootfstype=ext4 quiet panic=10
EOF

# Keep single init owner: S50pu2pny manages mosquitto, dnsmasq-ap, hostapd, and opt-in dropbear
rm -f "${TARGET_DIR}/etc/init.d/S50dropbear" \
      "${TARGET_DIR}/etc/init.d/S50mosquitto" \
      "${TARGET_DIR}/etc/init.d/S80dnsmasq"

# Ensure executable bits on PU2PNY init and helper scripts
chmod 0755 \
	"${TARGET_DIR}/etc/init.d/S50pu2pny" \
	"${TARGET_DIR}/usr/local/bin/pu2pnyd" \
	"${TARGET_DIR}/usr/local/sbin/"* 2>/dev/null || true

# Write genimage.cfg for Allwinner U-Boot SPL (8 KiB raw offset) + GPT + rootfs at 1 MiB
cat > "${BINARIES_DIR}/genimage.cfg" <<EOF
image sdcard.img {
	partition u-boot {
		in-partition-table = false
		image = "u-boot-sunxi-with-spl.bin"
		offset = 8K
		size = 1000K
	}

	hdimage {
		partition-table-type = "gpt"
		gpt-location = 1008K
		gpt-no-backup = true
	}

	partition rootfs {
		offset = 1M
		image = "rootfs.ext4"
		partition-uuid = ${PARTUUID}
	}
}
EOF
