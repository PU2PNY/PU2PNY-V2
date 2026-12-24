PU2PNY_P25CLIENTS_VERSION = 0e549af0ff32ce2ca5c3f8ab499e75ee1f853241
PU2PNY_P25CLIENTS_SITE = $(call github,g4klx,P25Clients,$(PU2PNY_P25CLIENTS_VERSION))
PU2PNY_P25CLIENTS_SOURCE = P25Clients-$(PU2PNY_P25CLIENTS_VERSION).tar.gz
PU2PNY_P25CLIENTS_LICENSE = GPL-2.0+
PU2PNY_P25CLIENTS_LICENSE_FILES = LICENCE
PU2PNY_P25CLIENTS_DEPENDENCIES = mosquitto json-for-modern-cpp

define PU2PNY_P25CLIENTS_BUILD_CMDS
	printf 'const char *gitversion = "%s";\n' '$(PU2PNY_P25CLIENTS_VERSION)' > $(@D)/P25Gateway/GitVersion.h
	$(TARGET_MAKE_ENV) $(MAKE) -C $(@D)/P25Gateway -o GitVersion.h \
		CXX="$(TARGET_CXX)" \
		CFLAGS="$(TARGET_CXXFLAGS) -std=c++17 -pthread -MMD -MD -include cstdint" \
		LDFLAGS="$(TARGET_LDFLAGS)" \
		LIBS="-lpthread -lmosquitto" \
		P25Gateway
endef

define PU2PNY_P25CLIENTS_INSTALL_TARGET_CMDS
	$(INSTALL) -D -m 0755 $(@D)/P25Gateway/P25Gateway $(TARGET_DIR)/usr/local/bin/P25Gateway
endef

$(eval $(generic-package))
