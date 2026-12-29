PU2PNY_XOMBE_VERSION = 1.0
PU2PNY_XOMBE_SITE = $(BR2_EXTERNAL_PU2PNY_V2_UNIVERSAL_PATH)/../../third_party/xombe
PU2PNY_XOMBE_SITE_METHOD = local
PU2PNY_XOMBE_LICENSE = MIT
PU2PNY_XOMBE_CONF_OPTS = -DCMAKE_BUILD_TYPE=Release -DXOMBE_WERROR=OFF -DXOMBE_BUILD_TESTS=OFF -DXOMBE_BUILD_TOOLS=ON -DXOMBE_INSTALL=ON -DBUILD_SHARED_LIBS=OFF

define PU2PNY_XOMBE_INSTALL_TARGET_CMDS
	for b in xombe-xc xombe-enc xombe-dec; do \
		if [ -x "$(PU2PNY_XOMBE_BUILDDIR)/$$b" ]; then \
			$(INSTALL) -D -m 0755 "$(PU2PNY_XOMBE_BUILDDIR)/$$b" "$(TARGET_DIR)/usr/local/bin/$$b"; \
		elif [ -x "$(@D)/$$b" ]; then \
			$(INSTALL) -D -m 0755 "$(@D)/$$b" "$(TARGET_DIR)/usr/local/bin/$$b"; \
		fi; \
	done
endef

$(eval $(cmake-package))
