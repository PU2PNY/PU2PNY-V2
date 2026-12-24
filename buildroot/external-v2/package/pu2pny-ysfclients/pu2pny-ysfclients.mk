PU2PNY_YSFCLIENTS_VERSION = 2aaaa24188781aa687d10332ba63bcdd918c06e2
PU2PNY_YSFCLIENTS_SITE = $(call github,g4klx,YSFClients,$(PU2PNY_YSFCLIENTS_VERSION))
PU2PNY_YSFCLIENTS_SOURCE = YSFClients-$(PU2PNY_YSFCLIENTS_VERSION).tar.gz
PU2PNY_YSFCLIENTS_LICENSE = GPL-2.0+
PU2PNY_YSFCLIENTS_LICENSE_FILES = LICENCE
PU2PNY_YSFCLIENTS_DEPENDENCIES = mosquitto json-for-modern-cpp

define PU2PNY_YSFCLIENTS_BUILD_CMDS
	printf 'const char *gitversion = "%s";\n' '$(PU2PNY_YSFCLIENTS_VERSION)' > $(@D)/YSFGateway/GitVersion.h
	printf 'const char *gitversion = "%s";\n' '$(PU2PNY_YSFCLIENTS_VERSION)' > $(@D)/DGIdGateway/GitVersion.h
	$(TARGET_MAKE_ENV) $(MAKE) -C $(@D)/YSFGateway -o GitVersion.h \
		CXX="$(TARGET_CXX)" \
		CFLAGS="$(TARGET_CXXFLAGS) -std=c++17 -Wno-psabi -pthread -MMD -MD -include cstdint" \
		LDFLAGS="$(TARGET_LDFLAGS)" \
		LIBS="-lm -lpthread -lmosquitto" \
		YSFGateway
	$(TARGET_MAKE_ENV) $(MAKE) -C $(@D)/DGIdGateway -o GitVersion.h \
		CXX="$(TARGET_CXX)" \
		CFLAGS="$(TARGET_CXXFLAGS) -std=c++17 -Wno-psabi -pthread -MMD -MD -include cstdint" \
		LDFLAGS="$(TARGET_LDFLAGS)" \
		LIBS="-lm -lpthread -lmosquitto" \
		DGIdGateway
endef

define PU2PNY_YSFCLIENTS_INSTALL_TARGET_CMDS
	$(INSTALL) -D -m 0755 $(@D)/YSFGateway/YSFGateway $(TARGET_DIR)/usr/local/bin/YSFGateway
	$(INSTALL) -D -m 0755 $(@D)/DGIdGateway/DGIdGateway $(TARGET_DIR)/usr/local/bin/DGIdGateway
endef

$(eval $(generic-package))
