/**
 * Lightsoft fork (LIGH-834): the Lightica mark and name, shown in place of the
 * Multica wordmark in the Lightica build. The path is the same mark as
 * packages/ui/components/common/lightica-icon.tsx (mobile does not depend on
 * @multica/ui).
 */
import { View } from "react-native";
import Svg, { Path } from "react-native-svg";
import { Text } from "@/components/ui/text";
import { MulticaLogo } from "@/components/brand/multica-logo";
import { IS_LIGHTICA, LIGHTICA_NAME } from "@/lightsoft/brand";
import { THEME } from "@/lib/theme";
import { useColorScheme } from "@/lib/use-color-scheme";

const LIGHTICA_MARK_PATH =
  "M437.5 96.5 512 152 298.5 298.5ZM586.5 96.5 512 152 725.5 298.5Z" +
  "M927.5 437.5 872 512 725.5 298.5ZM927.5 586.5 872 512 725.5 725.5Z" +
  "M586.5 927.5 512 872 725.5 725.5ZM437.5 927.5 512 872 298.5 725.5Z" +
  "M96.5 586.5 152 512 298.5 725.5ZM96.5 437.5 152 512 298.5 298.5Z";

interface BrandLogoProps {
  /** Rendered height in points. */
  size?: number;
}

function LighticaLogo({ size = 24 }: BrandLogoProps) {
  const { isDarkColorScheme } = useColorScheme();
  const color = isDarkColorScheme ? THEME.dark.foreground : THEME.light.foreground;
  const mark = size * 1.4;
  return (
    <View
      className="flex-row items-center gap-2"
      accessible
      accessibilityRole="image"
      accessibilityLabel={LIGHTICA_NAME}
    >
      <Svg width={mark} height={mark} viewBox="96 96 832 832">
        <Path d={LIGHTICA_MARK_PATH} fill={color} />
      </Svg>
      <Text className="font-semibold text-foreground" // The Text primitive's fixed line height would clip the ascenders.
        style={{ fontSize: size, lineHeight: size * 1.3 }}>
        {LIGHTICA_NAME}
      </Text>
    </View>
  );
}

/** The logo of whichever brand this build carries. */
export function BrandLogo({ size }: BrandLogoProps) {
  return IS_LIGHTICA ? <LighticaLogo size={size} /> : <MulticaLogo size={size} />;
}
