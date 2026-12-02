import { useState } from 'react';
import { Platform, Pressable, StyleSheet, Text, View, useColorScheme } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

export default function HomeScreen() {
  const dark = useColorScheme() === 'dark';
  const c = dark ? colors.dark : colors.light;
  const [taps, setTaps] = useState(0);

  return (
    <SafeAreaView style={[styles.screen, { backgroundColor: c.background }]}>
      <View style={styles.content}>
        <View style={[styles.badge, { backgroundColor: c.accentSoft }]}>
          <Text style={styles.emoji}>📱</Text>
        </View>
        <Text style={[styles.title, { color: c.text }]}>Your mobile app</Text>
        <Text style={[styles.subtitle, { color: c.muted }]}>
          Running on {Platform.OS === 'web' ? 'the web preview' : Platform.OS === 'ios' ? 'iPhone' : 'Android'}.
          Ask for a change and watch it update here and on your phone.
        </Text>

        <Pressable
          onPress={() => setTaps((n) => n + 1)}
          style={({ pressed }) => [styles.button, { backgroundColor: c.accent, opacity: pressed ? 0.85 : 1 }]}
        >
          <Text style={styles.buttonText}>{taps === 0 ? 'Tap me' : `Tapped ${taps} ${taps === 1 ? 'time' : 'times'}`}</Text>
        </Pressable>
      </View>
    </SafeAreaView>
  );
}

const colors = {
  light: { background: '#F7F7FA', text: '#111318', muted: '#5B616E', accent: '#4F46E5', accentSoft: '#E6E4FD' },
  dark: { background: '#0E0F13', text: '#F3F4F6', muted: '#A0A6B2', accent: '#818CF8', accentSoft: '#25244A' },
};

const styles = StyleSheet.create({
  screen: { flex: 1 },
  content: { flex: 1, alignItems: 'center', justifyContent: 'center', padding: 24, gap: 16 },
  badge: { width: 88, height: 88, borderRadius: 28, alignItems: 'center', justifyContent: 'center' },
  emoji: { fontSize: 44 },
  title: { fontSize: 30, fontWeight: '700', textAlign: 'center' },
  subtitle: { fontSize: 16, lineHeight: 23, textAlign: 'center', maxWidth: 340 },
  button: { marginTop: 8, paddingVertical: 14, paddingHorizontal: 28, borderRadius: 14 },
  buttonText: { color: '#FFFFFF', fontSize: 16, fontWeight: '600' },
});
