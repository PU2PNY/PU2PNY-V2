PU2PNY_FMGATEWAY_VERSION = 38c27d3675c8ee88cd7b6b2cd8d2c24c69b7f192
PU2PNY_FMGATEWAY_SITE = $(call github,g4klx,FMGateway,$(PU2PNY_FMGATEWAY_VERSION))
PU2PNY_FMGATEWAY_SOURCE = FMGateway-$(PU2PNY_FMGATEWAY_VERSION).tar.gz
PU2PNY_FMGATEWAY_LICENSE = GPL-2.0+
PU2PNY_FMGATEWAY_LICENSE_FILES = LICENCE
PU2PNY_FMGATEWAY_DEPENDENCIES = mosquitto json-for-modern-cpp libmd

define PU2PNY_FMGATEWAY_BUILD_CMDS
	printf 'const char *gitversion = "%s";\n' '$(PU2PNY_FMGATEWAY_VERSION)' > $(@D)/GitVersion.h
	$(TARGET_MAKE_ENV) $(MAKE) -C $(@D) -o GitVersion.h \
		CXX="$(TARGET_CXX)" \
		CFLAGS="$(TARGET_CXXFLAGS) -pthread -MMD -MD -include cstdint" \
		LDFLAGS="$(TARGET_LDFLAGS)" \
		LIBS="-lpthread -lmd -lmosquitto -lresolv" \
		FMGateway
endef

define PU2PNY_FMGATEWAY_INSTALL_TARGET_CMDS
	$(INSTALL) -D -m 0755 $(@D)/FMGateway $(TARGET_DIR)/usr/local/bin/FMGateway
endef

$(eval $(generic-package))
