PU2PNY_DSTARGATEWAY_VERSION = 0c1dbb5bd473f3e8f2380d13a6f2592a0844f046
PU2PNY_DSTARGATEWAY_SITE = $(call github,F4FXL,DStarGateway,$(PU2PNY_DSTARGATEWAY_VERSION))
PU2PNY_DSTARGATEWAY_SOURCE = DStarGateway-$(PU2PNY_DSTARGATEWAY_VERSION).tar.gz
PU2PNY_DSTARGATEWAY_LICENSE = GPL-2.0+
PU2PNY_DSTARGATEWAY_LICENSE_FILES = LICENSE
PU2PNY_DSTARGATEWAY_DEPENDENCIES = libcurl boost

define PU2PNY_DSTARGATEWAY_BUILD_CMDS
	printf '#pragma once\n#include <string>\nconst std::string gitversion("%s");\nconst std::string gitBranch("pu2pny-v2");\n' \
		'$(PU2PNY_DSTARGATEWAY_VERSION)' > $(@D)/VersionInfo/GitVersion.h
	$(TARGET_MAKE_ENV) $(MAKE) -C $(@D) \
		CC="$(TARGET_CXX)" \
		AR="$(TARGET_AR)" \
		CPPFLAGS="$(TARGET_CXXFLAGS) -std=c++17 -O2 -Wno-error -include cstdint" \
		LDFLAGS="$(TARGET_LDFLAGS) -lcurl -pthread" \
		DStarGateway/dstargateway DGWRemoteControl/dgwremotecontrol
endef

define PU2PNY_DSTARGATEWAY_INSTALL_TARGET_CMDS
	$(INSTALL) -D -m 0755 $(@D)/DStarGateway/dstargateway $(TARGET_DIR)/usr/local/bin/dstargateway
	ln -sf dstargateway $(TARGET_DIR)/usr/local/bin/DStarGateway
	$(INSTALL) -D -m 0755 $(@D)/DGWRemoteControl/dgwremotecontrol $(TARGET_DIR)/usr/local/bin/dgwremotecontrol
	mkdir -p $(TARGET_DIR)/usr/local/share/dstargateway.d
	cp -a $(@D)/Data/*.txt $(TARGET_DIR)/usr/local/share/dstargateway.d/ 2>/dev/null || true
endef

$(eval $(generic-package))
