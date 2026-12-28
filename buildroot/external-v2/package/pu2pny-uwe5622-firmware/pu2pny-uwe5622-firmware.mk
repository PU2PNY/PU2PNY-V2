################################################################################
#
# pu2pny-uwe5622-firmware
#
################################################################################

PU2PNY_UWE5622_FIRMWARE_VERSION = 0fd4fb898218bca0624868aedefa4c1ed87570d3
PU2PNY_UWE5622_FIRMWARE_SITE = https://raw.githubusercontent.com/armbian/firmware/$(PU2PNY_UWE5622_FIRMWARE_VERSION)
PU2PNY_UWE5622_FIRMWARE_SOURCE = wcnmodem.bin
PU2PNY_UWE5622_FIRMWARE_EXTRA_DOWNLOADS = wifi_2355b001_1ant.ini
PU2PNY_UWE5622_FIRMWARE_LICENSE = Proprietary

define PU2PNY_UWE5622_FIRMWARE_EXTRACT_CMDS
	cp $(PU2PNY_UWE5622_FIRMWARE_DL_DIR)/wcnmodem.bin $(@D)/wcnmodem.bin
	cp $(PU2PNY_UWE5622_FIRMWARE_DL_DIR)/wifi_2355b001_1ant.ini $(@D)/wifi_2355b001_1ant.ini
endef

define PU2PNY_UWE5622_FIRMWARE_INSTALL_TARGET_CMDS
	$(INSTALL) -D -m 0644 $(@D)/wcnmodem.bin $(TARGET_DIR)/lib/firmware/uwe5622/wcnmodem.bin
	$(INSTALL) -D -m 0644 $(@D)/wcnmodem.bin $(TARGET_DIR)/lib/firmware/wcnmodem.bin
	$(INSTALL) -D -m 0644 $(@D)/wifi_2355b001_1ant.ini $(TARGET_DIR)/lib/firmware/uwe5622/wifi_2355b001_1ant.ini
	$(INSTALL) -D -m 0644 $(@D)/wifi_2355b001_1ant.ini $(TARGET_DIR)/lib/firmware/wifi_2355b001_1ant.ini
endef

$(eval $(generic-package))
