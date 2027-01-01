# kotlinx.serialization: keep the generated serializers of our DTOs.
-keepattributes *Annotation*, InnerClasses
-dontnote kotlinx.serialization.**
-keepclassmembers class kotlinx.serialization.json.** { *** Companion; }
-keepclasseswithmembers class kotlinx.serialization.json.** { kotlinx.serialization.KSerializer serializer(...); }
-keep,includedescriptorclasses class com.hworks.hbetterbot.**$$serializer { *; }
-keepclassmembers class com.hworks.hbetterbot.** { *** Companion; }
-keepclasseswithmembers class com.hworks.hbetterbot.** { kotlinx.serialization.KSerializer serializer(...); }
# OkHttp ships its own rules; these silence optional platform warnings.
-dontwarn okhttp3.internal.platform.**
-dontwarn org.conscrypt.**
-dontwarn org.bouncycastle.**
-dontwarn org.openjsse.**
