################################################################################
#
# pu2pny-uwe5622
#
################################################################################

PU2PNY_UWE5622_VERSION = 9b462ae09f8ed9ec48ad1ed986b3b1f0f0f6d2d0
PU2PNY_UWE5622_SITE = $(call github,armbian,drivers,$(PU2PNY_UWE5622_VERSION))
PU2PNY_UWE5622_SOURCE = armbian-drivers-$(PU2PNY_UWE5622_VERSION).tar.gz
PU2PNY_UWE5622_LICENSE = GPL-2.0
PU2PNY_UWE5622_MODULE_SUBDIRS = uwe5622

PU2PNY_UWE5622_MODULE_MAKE_OPTS = \
	CONFIG_AW_WIFI_DEVICE_UWE5622=y \
	CONFIG_WLAN_UWE5622=m \
	CONFIG_TTY_OVERY_SDIO=m

define PU2PNY_UWE5622_LINUX_CONFIG_FIXUPS
	$(call KCONFIG_ENABLE_OPT,CONFIG_WIRELESS)
	$(call KCONFIG_ENABLE_OPT,CONFIG_CFG80211)
	$(call KCONFIG_ENABLE_OPT,CONFIG_CFG80211_WEXT)
	$(call KCONFIG_ENABLE_OPT,CONFIG_MAC80211)
	$(call KCONFIG_ENABLE_OPT,CONFIG_MMC)
	$(call KCONFIG_ENABLE_OPT,CONFIG_PM)
endef

$(eval $(kernel-module))
$(eval $(generic-package))
