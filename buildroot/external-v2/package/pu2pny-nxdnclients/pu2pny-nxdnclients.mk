PU2PNY_NXDNCLIENTS_VERSION = 89230860a19ebe2228179703314af538695f79b1
PU2PNY_NXDNCLIENTS_SITE = $(call github,g4klx,NXDNClients,$(PU2PNY_NXDNCLIENTS_VERSION))
PU2PNY_NXDNCLIENTS_SOURCE = NXDNClients-$(PU2PNY_NXDNCLIENTS_VERSION).tar.gz
PU2PNY_NXDNCLIENTS_LICENSE = GPL-2.0+
PU2PNY_NXDNCLIENTS_LICENSE_FILES = LICENCE
PU2PNY_NXDNCLIENTS_DEPENDENCIES = mosquitto json-for-modern-cpp

define PU2PNY_NXDNCLIENTS_BUILD_CMDS
	printf 'const char *gitversion = "%s";\n' '$(PU2PNY_NXDNCLIENTS_VERSION)' > $(@D)/NXDNGateway/GitVersion.h
	$(TARGET_MAKE_ENV) $(MAKE) -C $(@D)/NXDNGateway -o GitVersion.h \
		CXX="$(TARGET_CXX)" \
		CFLAGS="$(TARGET_CXXFLAGS) -std=c++17 -Wno-psabi -pthread -MMD -MD -include cstdint" \
		LDFLAGS="$(TARGET_LDFLAGS)" \
		LIBS="-lpthread -lmosquitto" \
		NXDNGateway
endef

define PU2PNY_NXDNCLIENTS_INSTALL_TARGET_CMDS
	$(INSTALL) -D -m 0755 $(@D)/NXDNGateway/NXDNGateway $(TARGET_DIR)/usr/local/bin/NXDNGateway
endef

$(eval $(generic-package))
