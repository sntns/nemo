package plan

const loadNodePrefix = "load:"

// NodeID returns the ID of a node, such as installation:api or
// network:shop_default. For the node that loads an image, use LoadImageNodeID.
func NodeID(kind Kind, name string) string {
	return string(kind) + ":" + name
}

// LoadImageNodeID returns the ID of the node that loads an image. The node that
// removes the same image has another ID, NodeID(KindImage, imageName), because a
// down may load an image, use it and then remove it.
func LoadImageNodeID(imageName string) string {
	return loadNodePrefix + imageName
}
