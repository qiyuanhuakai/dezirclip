//! Reject ambiguous keys even in dynamic recipe and expression subtrees.
//! Keep the typed decoding error and its exact path for CLI diagnostics.
use serde::de::{self, DeserializeOwned, MapAccess, SeqAccess, Visitor};
use serde::{Deserialize, Deserializer};
use std::collections::HashSet;
use std::fmt;

#[derive(Clone, Copy)]
struct Checked(u8);

impl<'de> de::DeserializeSeed<'de> for Checked {
    type Value = Self;
    fn deserialize<D: Deserializer<'de>>(self, de: D) -> Result<Self, D::Error> {
        // Stop before decoding recursive layout enums or constructing an untyped tree.
        if self.0 > 48 {
            return Err(de::Error::custom(
                "nesting exceeds 48 levels, simplify this subtree",
            ));
        }
        de.deserialize_any(self)
    }
}

impl<'de> Deserialize<'de> for Checked {
    fn deserialize<D: Deserializer<'de>>(de: D) -> Result<Self, D::Error> {
        de.deserialize_any(Checked(0))
    }
}

impl<'de> Visitor<'de> for Checked {
    type Value = Self;
    fn expecting(&self, out: &mut fmt::Formatter<'_>) -> fmt::Result {
        out.write_str("a JSON value")
    }
    fn visit_str<E: de::Error>(self, _: &str) -> Result<Self, E> {
        Ok(self)
    }
    fn visit_bool<E: de::Error>(self, _: bool) -> Result<Self, E> {
        Ok(self)
    }
    fn visit_i64<E: de::Error>(self, _: i64) -> Result<Self, E> {
        Ok(self)
    }
    fn visit_u64<E: de::Error>(self, _: u64) -> Result<Self, E> {
        Ok(self)
    }
    fn visit_f64<E: de::Error>(self, _: f64) -> Result<Self, E> {
        Ok(self)
    }
    fn visit_unit<E: de::Error>(self) -> Result<Self, E> {
        Ok(self)
    }

    fn visit_map<A: MapAccess<'de>>(self, mut map: A) -> Result<Self, A::Error> {
        let mut seen = HashSet::new();
        while let Some(key) = map.next_key::<String>()? {
            if !seen.insert(key.clone()) {
                return Err(de::Error::custom(format!(
                    "duplicate field {key:?}, keep a single definition"
                )));
            }
            map.next_value_seed(Checked(self.0 + 1))?;
        }
        Ok(self)
    }
    fn visit_seq<A: SeqAccess<'de>>(self, mut seq: A) -> Result<Self, A::Error> {
        while seq.next_element_seed(Checked(self.0 + 1))?.is_some() {}
        Ok(self)
    }
}

fn decode<T: DeserializeOwned>(bytes: &[u8], file: &str) -> Result<T, String> {
    let mut deserializer = serde_json::Deserializer::from_slice(bytes);
    let value = serde_path_to_error::deserialize(&mut deserializer)
        .map_err(|e| format!("{file} at {}: {}", e.path(), e.inner()))?;
    deserializer.end().map_err(|e| format!("{file}: {e}"))?;
    Ok(value)
}

pub(super) fn read<T: DeserializeOwned>(bytes: &[u8], file: &str) -> Result<T, String> {
    decode::<Checked>(bytes, file)?;
    decode(bytes, file)
}

// Match the common Native reader. Older optional outer metadata can be null.
pub(super) fn concrete(value: &serde_json::Value, path: &str) -> Result<(), String> {
    use serde_json::Value;
    match value {
        Value::Null => return Err(format!("{path}: omit this field instead of using null")),
        Value::Array(items) => {
            for (i, item) in items.iter().enumerate() {
                concrete(item, &format!("{path}[{i}]"))?
            }
        }
        Value::Object(object) => {
            for (k, v) in object {
                concrete(v, &format!("{path}.{k}"))?
            }
        }
        _ => (),
    }
    Ok(())
}
#[cfg(test)]
#[test]
fn deep_or_ambiguous_fields_never_reach_the_layout_decoder() {
    let input = format!("{}0{}", "[".repeat(400), "]".repeat(400));
    assert!(read::<serde_json::Value>(input.as_bytes(), "test")
        .unwrap_err()
        .contains("nesting"));
    let input = br#"{"layers":[{"type":"first","\u0074ype":"second"}]}"#;
    assert!(read::<serde_json::Value>(input, "test")
        .unwrap_err()
        .contains("duplicate field"));
}
