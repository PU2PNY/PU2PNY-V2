PU2PNY_DMRGATEWAY_VERSION = 45135141068e2f3581806c5c1600237841daa93e
PU2PNY_DMRGATEWAY_SITE = $(call github,g4klx,DMRGateway,$(PU2PNY_DMRGATEWAY_VERSION))
PU2PNY_DMRGATEWAY_SOURCE = DMRGateway-$(PU2PNY_DMRGATEWAY_VERSION).tar.gz
PU2PNY_DMRGATEWAY_LICENSE = GPL-2.0+
PU2PNY_DMRGATEWAY_LICENSE_FILES = LICENCE
PU2PNY_DMRGATEWAY_DEPENDENCIES = mosquitto json-for-modern-cpp

define PU2PNY_DMRGATEWAY_BUILD_CMDS
	printf 'const char *gitversion = "%s";\n' '$(PU2PNY_DMRGATEWAY_VERSION)' > $(@D)/GitVersion.h
	$(TARGET_MAKE_ENV) $(MAKE) -C $(@D) -o GitVersion.h \
		CXX="$(TARGET_CXX)" \
		CFLAGS="$(TARGET_CXXFLAGS) -std=c++17 -pthread -MMD -MD" \
		LDFLAGS="$(TARGET_LDFLAGS)" \
		LIBS="-lpthread -lmosquitto" \
		DMRGateway
endef

define PU2PNY_DMRGATEWAY_INSTALL_TARGET_CMDS
	$(INSTALL) -D -m 0755 $(@D)/DMRGateway $(TARGET_DIR)/usr/local/bin/DMRGateway
	$(INSTALL) -D -m 0644 $(@D)/XLXHosts.txt $(TARGET_DIR)/usr/local/share/pu2pny/hosts/XLXHosts.txt
endef

$(eval $(generic-package))
