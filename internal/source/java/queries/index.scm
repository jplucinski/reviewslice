(package_declaration
  (scoped_identifier) @package)

(import_declaration
  (scoped_identifier) @import)

(class_declaration
  name: (identifier) @class.name)

(interface_declaration
  name: (identifier) @interface.name)

(enum_declaration
  name: (identifier) @enum.name)

(record_declaration
  name: (identifier) @record.name)

(method_declaration
  name: (identifier) @method.name
  parameters: (formal_parameters) @method.params)

(field_declaration
  (modifiers)? @field.modifiers
  type: (_) @field.type
  declarator: (variable_declarator name: (identifier) @field.name))

(annotation
  name: (_) @annotation)

(marker_annotation
  name: (identifier) @marker.annotation)
