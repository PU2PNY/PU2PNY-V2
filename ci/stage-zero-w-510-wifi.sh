#!/usr/bin/env bash
# Install the exact Wi-Fi authenticator used by the verified 5.10 ARM32 image.
set -euo pipefail
baseline=$1
target=$2
private="$target/usr/lib/pu2pny-wpa510"
lib="$baseline/usr/lib/arm-linux-gnueabihf"
test "$(cat "$baseline/etc/2pny/version")" = 5.10.000
check(){
    printf '%s  %s\n' "$1" "$2" | sha256sum -c -
}
check e15e00316ec2042eac88f226be5220dacae86e77965783bbe424a15983847f81 "$baseline/usr/sbin/wpa_supplicant"
check c0169c8e21f83128eb4fc59a523b38ba62d9fe490146ceaf2a9e5eac979f5845 "$baseline/usr/sbin/wpa_cli"
check 2da06e4a805d63488cabc8f35c744eaba2c9e64090e007d315281dc43f28c20e "$lib/libcrypto.so.3"
check 5ea1b880c23c8ccfcac3e0af03f7cd0e68ee80c2e54a86836398fd59bcadcbd5 "$lib/libssl.so.3"
check 5252f5cdceeee1729c7475fed71bbf71fac86cb0ec2d1274ee81444fcb27543e "$lib/libpcsclite.so.1"
install -D -m 0755 "$baseline/usr/sbin/wpa_supplicant" "$private/wpa_supplicant"
install -D -m 0755 "$baseline/usr/sbin/wpa_cli" "$target/usr/sbin/wpa_cli"
for file in libcrypto.so.3 libssl.so.3 libpcsclite.so.1; do
    install -m 0644 "$lib/$file" "$private/$file"
done
for package in wpasupplicant libssl3 libpcsclite1; do
    install -D -m 0644 "$baseline/usr/share/doc/$package/copyright" \
        "$target/usr/share/doc/pu2pny-wpa510/$package.copyright"
done
cat >"$target/usr/sbin/wpa_supplicant" <<'WRAPPER'
#!/bin/sh
export LD_LIBRARY_PATH=/usr/lib/pu2pny-wpa510
exec /usr/lib/pu2pny-wpa510/wpa_supplicant "$@"
WRAPPER
chmod 0755 "$target/usr/sbin/wpa_supplicant"
