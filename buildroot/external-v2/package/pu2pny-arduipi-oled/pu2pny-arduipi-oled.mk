PU2PNY_ARDUIPI_OLED_VERSION = 4119148b051a6975816de2319eb6d11f6769499d
PU2PNY_ARDUIPI_OLED_SITE = $(call github,hallard,ArduiPi_OLED,$(PU2PNY_ARDUIPI_OLED_VERSION))
PU2PNY_ARDUIPI_OLED_SOURCE = ArduiPi_OLED-$(PU2PNY_ARDUIPI_OLED_VERSION).tar.gz
PU2PNY_ARDUIPI_OLED_LICENSE = BSD-3-Clause
PU2PNY_ARDUIPI_OLED_INSTALL_STAGING = YES
PU2PNY_ARDUIPI_OLED_DEPENDENCIES = i2c-tools

define PU2PNY_ARDUIPI_OLED_BUILD_CMDS
	$(TARGET_CXX) $(TARGET_CXXFLAGS) -fPIC -fno-rtti -Wall -c $(@D)/ArduiPi_OLED.cpp -o $(@D)/ArduiPi_OLED.o
	$(TARGET_CXX) $(TARGET_CXXFLAGS) -fPIC -fno-rtti -Wall -c $(@D)/Adafruit_GFX.cpp -o $(@D)/Adafruit_GFX.o
	$(TARGET_CC) $(TARGET_CFLAGS) -fPIC -Wall -c $(@D)/bcm2835.c -o $(@D)/bcm2835.o
	$(TARGET_CXX) $(TARGET_CXXFLAGS) -fPIC -fno-rtti -Wall -c $(@D)/Wrapper.cpp -o $(@D)/Wrapper.o
	$(TARGET_CXX) -shared -Wl,-soname,libArduiPi_OLED.so.1 $(TARGET_LDFLAGS) \
		-o $(@D)/libArduiPi_OLED.so.1.0 \
		$(@D)/ArduiPi_OLED.o $(@D)/Adafruit_GFX.o $(@D)/bcm2835.o $(@D)/Wrapper.o -li2c
endef

define PU2PNY_ARDUIPI_OLED_INSTALL_STAGING_CMDS
	$(INSTALL) -D -m 0755 $(@D)/libArduiPi_OLED.so.1.0 $(STAGING_DIR)/usr/lib/libArduiPi_OLED.so.1.0
	ln -sf libArduiPi_OLED.so.1.0 $(STAGING_DIR)/usr/lib/libArduiPi_OLED.so.1
	ln -sf libArduiPi_OLED.so.1.0 $(STAGING_DIR)/usr/lib/libArduiPi_OLED.so
	$(INSTALL) -D -m 0644 $(@D)/Adafruit_GFX.h $(STAGING_DIR)/usr/include/Adafruit_GFX.h
	$(INSTALL) -D -m 0644 $(@D)/ArduiPi_OLED.h $(STAGING_DIR)/usr/include/ArduiPi_OLED.h
	$(INSTALL) -D -m 0644 $(@D)/ArduiPi_OLED_lib.h $(STAGING_DIR)/usr/include/ArduiPi_OLED_lib.h
	$(INSTALL) -D -m 0644 $(@D)/bcm2835.h $(STAGING_DIR)/usr/include/bcm2835.h
endef

define PU2PNY_ARDUIPI_OLED_INSTALL_TARGET_CMDS
	$(INSTALL) -D -m 0755 $(@D)/libArduiPi_OLED.so.1.0 $(TARGET_DIR)/usr/lib/libArduiPi_OLED.so.1.0
	ln -sf libArduiPi_OLED.so.1.0 $(TARGET_DIR)/usr/lib/libArduiPi_OLED.so.1
	ln -sf libArduiPi_OLED.so.1.0 $(TARGET_DIR)/usr/lib/libArduiPi_OLED.so
endef

$(eval $(generic-package))
