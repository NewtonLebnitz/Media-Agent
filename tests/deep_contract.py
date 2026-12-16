"""Fixed answers for V2.1.5. Import the implementation only after defining the oracle.
All cue and source intervals here are integer milliseconds, half-open.
"""
# A/B are timelines in arbitrary input names, initial source position, length.
# In an inversion both items are marked reordered. They need not both have been dragged.
X=("x",0,1000)
Y=("y",0,1000)
Z=("z",0,1000)
P=("p",0,600)
CASES=[
    ("identical",[X],[X],["kept"]),
    ("prepend",[X],[P,X],["added","shifted"]),
    ("append",[X],[X,Y],["added","kept"]),
    ("remove front",[P,X],[X],["removed","shifted"]),
    ("remove end",[X,Y],[X],["kept","removed"]),
    ("delete inside",[X,Y,Z],[X,Z],["kept","removed","shifted"]),
    ("exchange",[X,Y],[Y,X],["reordered","reordered"]),
    ("move end",[X,Y,Z],[Z,X,Y],["reordered"]*3),
    ("unchanged prefix",[X,Y,Z],[X,Z,Y],["kept","reordered","reordered"]),
    ("duplicate",[X],[X,X],["ambiguous"]),
    ("two occurrences to one",[X,X],[X],["ambiguous"]),
    ("copied with other asset",[X,Y],[X,Y,X],["ambiguous","kept"]),
    ("replace same length",[X],[Y],["added","removed"]),
    ("partial trim",[X],[("x",250,750)],["removed","shifted"]),
    ("keep opening",[X],[("x",0,500)],["kept","removed"]),
    ("trim both ends",[X],[("x",100,800)],["removed","removed","shifted"]),
    ("split contiguous",[X],[("x",0,400),("x",400,600)],["kept","kept"]),
    ("insert in middle",[X],[("x",0,400),P,("x",400,600)],["kept","added","shifted"]),
    ("same source two takes",[("x",0,300),("x",600,400)],[("x",600,400),("x",0,300)],["reordered"]*2),
    ("overlapping repeated range",[X],[X,("x",300,300)],["kept","ambiguous","kept"]),
    ("partial overlap",[("x",250,750)],[("x",0,500)],["added","shifted","removed"]),
    ("no content",[],[],[]),
]
# kind, expected offset in milliseconds if aligned
CUES=[
    ([(0,700,"甲")],[(0,700,"甲")],"kept"),
    ([(0,700,"甲")],[(0,700,"乙")],"text"),
    ([(0,700,"甲")],[(100,800,"甲")],"timing"),
    ([(0,300,"甲乙")],[(0,120,"甲"),(120,300,"乙")],"split"),
    ([(0,120,"甲"),(120,300,"乙")],[(0,300,"甲乙")],"merged"),
    ([],[(200,500,"甲")],"added"),
    ([(0,700,"甲")],[],"removed"),
    ([(0,700,"甲\n乙")],[(0,700,"甲乙")],"text"),
    ([(0,700,"甲")],[(100,800,"乙")],"text_timing"),
]
