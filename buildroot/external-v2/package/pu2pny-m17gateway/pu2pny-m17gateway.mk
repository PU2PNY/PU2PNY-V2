PU2PNY_M17GATEWAY_VERSION = c72b989248b14005215469aa24eccc120b46efaa
PU2PNY_M17GATEWAY_SITE = $(call github,g4klx,M17Gateway,$(PU2PNY_M17GATEWAY_VERSION))
PU2PNY_M17GATEWAY_SOURCE = M17Gateway-$(PU2PNY_M17GATEWAY_VERSION).tar.gz
PU2PNY_M17GATEWAY_LICENSE = GPL-2.0+
PU2PNY_M17GATEWAY_LICENSE_FILES = LICENSE

define PU2PNY_M17GATEWAY_BUILD_CMDS
	printf 'const char *gitversion = "%s";\n' '$(PU2PNY_M17GATEWAY_VERSION)' > $(@D)/GitVersion.h
	$(TARGET_MAKE_ENV) $(MAKE) -C $(@D) -o GitVersion.h \
		CXX="$(TARGET_CXX)" \
		CFLAGS="$(TARGET_CXXFLAGS) -DHAVE_LOG_H -std=c++17 -pthread -include cstdint" \
		LDFLAGS="$(TARGET_LDFLAGS)" \
		LIBS="-lpthread" \
		M17Gateway
endef

define PU2PNY_M17GATEWAY_INSTALL_TARGET_CMDS
	$(INSTALL) -D -m 0755 $(@D)/M17Gateway $(TARGET_DIR)/usr/local/bin/M17Gateway
endef

$(eval $(generic-package))
